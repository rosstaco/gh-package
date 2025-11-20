package main

// Authentication flow inspired by:
// https://github.com/bradschwartz/docker-credential-ghcr-login/blob/main/auth/auth.go

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/cli/cli/v2/pkg/cmd/auth/login"
	"github.com/cli/cli/v2/pkg/cmd/auth/shared"
	"github.com/cli/cli/v2/pkg/cmd/factory"
	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/docker/cli/cli/config"
	"github.com/docker/cli/cli/config/configfile"
	"github.com/docker/cli/cli/config/types"
)

const (
	ghcrRegistry = "ghcr.io"
	ghHost       = "github.com"
)

// ensureDockerAuth ensures Docker is authenticated to GHCR using the current gh token
func ensureDockerAuth(requiresWrite bool) error {
	// Determine which scopes are required
	requiredScopes := "read:packages"
	if requiresWrite {
		requiredScopes = "write:packages"
	}
	
	// Check authentication and trigger login flow if needed
	if err := ensureValidToken(ghHost, requiredScopes); err != nil {
		return err
	}
	
	// Get the token after ensuring authentication
	token, _ := auth.TokenForHost(ghHost)

	// Verify the token is valid by fetching user info
	client, err := api.DefaultRESTClient()
	if err != nil {
		return fmt.Errorf("failed to create GitHub API client: %w", err)
	}

	var user struct {
		Login string `json:"login"`
	}
	if err := client.Get("user", &user); err != nil {
		return fmt.Errorf("failed to verify GitHub authentication: %w\nRun 'gh auth refresh' to refresh your token", err)
	}

	// Load Docker config
	cfg, err := config.Load(config.Dir())
	if err != nil {
		return fmt.Errorf("failed to load Docker config: %w", err)
	}

	// Store credentials using Docker's native credential helpers
	store := cfg.GetCredentialsStore(ghcrRegistry)

	authConfig := types.AuthConfig{
		Username:      user.Login,
		Password:      token,
		ServerAddress: ghcrRegistry,
	}

	if err := store.Store(authConfig); err != nil {
		// If native store fails, try storing in config file
		if err := storeInConfigFile(cfg, authConfig); err != nil {
			return fmt.Errorf("failed to store Docker credentials: %w", err)
		}
	}

	return nil
}

// storeInConfigFile stores credentials directly in Docker config file as fallback
func storeInConfigFile(cfg *configfile.ConfigFile, authConfig types.AuthConfig) error {
	authStr := authConfig.Username + ":" + authConfig.Password
	encodedAuth := base64.StdEncoding.EncodeToString([]byte(authStr))

	if cfg.AuthConfigs == nil {
		cfg.AuthConfigs = make(map[string]types.AuthConfig)
	}

	cfg.AuthConfigs[ghcrRegistry] = types.AuthConfig{
		Auth: encodedAuth,
	}

	return cfg.Save()
}

// getCurrentUser returns the currently authenticated GitHub user
func getCurrentUser() (string, error) {
	client, err := api.DefaultRESTClient()
	if err != nil {
		return "", err
	}

	var user struct {
		Login string `json:"login"`
	}
	if err := client.Get("user", &user); err != nil {
		return "", err
	}

	return user.Login, nil
}

// ensureValidToken checks for an existing token with required scopes.
// If not found or missing scopes, triggers the login flow.
func ensureValidToken(hostname string, requiredScopes string) error {
	token, tokenSource := auth.TokenForHost(hostname)
	
	if token == "" {
		fmt.Fprintf(os.Stderr, "⚠️  No GitHub token found (source: %s)\n", tokenSource)
		fmt.Fprintf(os.Stderr, "Starting authentication flow...\n\n")
		
		if err := loginFlow(hostname, requiredScopes); err != nil {
			return fmt.Errorf("authentication failed: %w", err)
		}
		
		fmt.Fprintf(os.Stderr, "✓ Authentication completed\n\n")
		return nil
	}
	
	// Check if token has required scopes
	if !hasRequiredScopes(hostname, requiredScopes, token) {
		fmt.Fprintf(os.Stderr, "⚠️  Token missing required scope: %s (source: %s)\n", requiredScopes, tokenSource)
		fmt.Fprintf(os.Stderr, "Requesting additional permissions...\n\n")
		
		if err := loginFlow(hostname, requiredScopes); err != nil {
			return fmt.Errorf("failed to refresh token with required scopes: %w", err)
		}
		
		fmt.Fprintf(os.Stderr, "✓ Permissions updated\n\n")
	}
	
	return nil
}

// hasRequiredScopes checks if the token has the required scopes using the GitHub API
func hasRequiredScopes(hostname string, requiredScopes string, token string) bool {
	scopes, _ := shared.GetScopes(http.DefaultClient, hostname, token)
	return strings.Contains(scopes, requiredScopes)
}

// loginFlow triggers the gh auth login flow with required scopes using the CLI API
func loginFlow(hostname string, requiredScopes string) error {
	cmdFactory := factory.New("gh-package")
	loginCmd := login.NewCmdLogin(cmdFactory, nil)
	
	// Prevent Cobra from redefining the help command and clear any args
	loginCmd.PersistentFlags().BoolP("help", "", false, "")
	loginCmd.SetArgs([]string{})
	
	// Set the required scopes
	flag := loginCmd.Flag("scopes")
	flag.Value.Set(requiredScopes)
	
	// Set the hostname
	flag = loginCmd.Flag("hostname")
	flag.Value.Set(hostname)
	
	return loginCmd.Execute()
}
