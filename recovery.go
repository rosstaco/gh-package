package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/cli/go-gh/v2/pkg/config"
)

// validateScopes checks if the current token has the required package scopes
func validateScopes() error {
	// Use the shared API to check scopes
	token, _ := auth.TokenForHost(ghHost)
	if token == "" {
		return fmt.Errorf("no GitHub token found\nRun: gh auth login")
	}

	if !hasRequiredScopes(ghHost, "read:packages", token) {
		return fmt.Errorf("token missing 'read:packages' scope\nRun: gh auth refresh -s read:packages")
	}

	return nil
}

// handleDockerFailure analyzes Docker command failures and provides recovery options
func handleDockerFailure(exitCode int) error {
	if exitCode == 0 {
		return nil
	}

	// Check if it's an authentication/authorization error
	if exitCode == 1 || exitCode == 125 {
		fmt.Fprintf(os.Stderr, "\n🔍 Checking authentication and access...\n\n")

		// Validate scopes
		if err := validateScopes(); err != nil {
			return err
		}

		// List available accounts
		if err := listAndSwitchAccounts(); err != nil {
			return err
		}
	}

	return fmt.Errorf("docker command failed with exit code %d", exitCode)
}

// listAndSwitchAccounts shows available GitHub accounts and allows switching
func listAndSwitchAccounts() error {
	cfg, err := config.Read(nil)
	if err != nil {
		return fmt.Errorf("failed to read gh config: %w", err)
	}

	hosts, err := cfg.Keys([]string{"hosts"})
	if err != nil {
		return fmt.Errorf("failed to get hosts: %w", err)
	}

	activeHost, _ := auth.DefaultHost()

	type account struct {
		User     string
		Host     string
		IsActive bool
	}

	var accounts []account
	for _, host := range hosts {
		user, err := cfg.Get([]string{"hosts", host, "user"})
		if err == nil && user != "" {
			isActive := (host == activeHost)
			accounts = append(accounts, account{User: user, Host: host, IsActive: isActive})
		}
	}

	if len(accounts) == 0 {
		fmt.Fprintf(os.Stderr, "No accounts found. Run: gh auth login\n")
		return nil
	}

	if len(accounts) == 1 && accounts[0].IsActive {
		fmt.Fprintf(os.Stderr, "Currently authenticated as: %s (%s)\n", accounts[0].User, accounts[0].Host)
		fmt.Fprintf(os.Stderr, "No other accounts available. Add another account with: gh auth login\n")
		return nil
	}

	fmt.Fprintf(os.Stderr, "Available GitHub accounts:\n\n")
	for i, acc := range accounts {
		marker := "  "
		if acc.IsActive {
			marker = "→ "
		}
		fmt.Fprintf(os.Stderr, "%s%d. %s (%s)\n", marker, i+1, acc.User, acc.Host)
	}
	fmt.Fprintf(os.Stderr, "\n")

	// Prompt for account selection
	fmt.Fprintf(os.Stderr, "Select an account to switch to (1-%d), or press Enter to skip: ", len(accounts))

	reader := bufio.NewReader(os.Stdin)
	input, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("failed to read input: %w", err)
	}

	input = strings.TrimSpace(input)
	if input == "" {
		return nil
	}

	var selection int
	if _, err := fmt.Sscanf(input, "%d", &selection); err != nil {
		return fmt.Errorf("invalid selection")
	}

	if selection < 1 || selection > len(accounts) {
		return fmt.Errorf("selection out of range")
	}

	selectedAccount := accounts[selection-1]
	if selectedAccount.IsActive {
		fmt.Fprintf(os.Stderr, "Already using account: %s (%s)\n", selectedAccount.User, selectedAccount.Host)
		return nil
	}

	// Switch to selected account
	fmt.Fprintf(os.Stderr, "Switching to account: %s (%s)\n", selectedAccount.User, selectedAccount.Host)
	switchCmd := exec.Command("gh", "auth", "switch", "--hostname", selectedAccount.Host, "--user", selectedAccount.User)
	switchCmd.Stdout = os.Stdout
	switchCmd.Stderr = os.Stderr

	if err := switchCmd.Run(); err != nil {
		return fmt.Errorf("failed to switch account: %w", err)
	}

	// Refresh Docker authentication with new account
	fmt.Fprintf(os.Stderr, "Updating Docker credentials...\n")
	if err := ensureDockerAuth(false); err != nil {
		return fmt.Errorf("failed to update Docker credentials: %w", err)
	}

	fmt.Fprintf(os.Stderr, "✓ Switched to %s and updated Docker credentials\n", selectedAccount.User)
	fmt.Fprintf(os.Stderr, "\nPlease retry your Docker command.\n")

	return nil
}

// checkPackageAccess verifies if the current user has access to a package
func checkPackageAccess(packageURL string) error {
	// Extract owner and package name from ghcr.io URL
	// Format: ghcr.io/owner/package:tag
	parts := strings.Split(packageURL, "/")
	if len(parts) < 2 {
		return fmt.Errorf("invalid package URL format")
	}

	client, err := api.DefaultRESTClient()
	if err != nil {
		return err
	}

	// Try to access package via GitHub Packages API
	// This is a simplified check - actual implementation would need to handle various package types
	owner := parts[0]
	packageName := parts[1]
	if strings.Contains(packageName, ":") {
		packageName = strings.Split(packageName, ":")[0]
	}

	endpoint := fmt.Sprintf("users/%s/packages/container/%s", owner, packageName)
	var pkg json.RawMessage
	if err := client.Get(endpoint, &pkg); err != nil {
		return fmt.Errorf("no access to package: %w", err)
	}

	return nil
}
