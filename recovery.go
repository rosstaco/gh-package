package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"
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
	// Get current account
	currentUser, err := getCurrentUser()
	if err != nil {
		return fmt.Errorf("failed to get current user: %w", err)
	}

	// Run gh auth status to get list of accounts
	cmd := exec.Command("gh", "auth", "status")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	
	if err := cmd.Run(); err != nil {
		// gh auth status returns non-zero even on success, check output instead
	}

	output := stdout.String() + stderr.String()
	accounts := parseAuthStatus(output)

	if len(accounts) <= 1 {
		fmt.Fprintf(os.Stderr, "Currently authenticated as: %s\n", currentUser)
		fmt.Fprintf(os.Stderr, "No other accounts available. Add another account with: gh auth login\n")
		return nil
	}

	fmt.Fprintf(os.Stderr, "Available GitHub accounts:\n\n")
	for i, account := range accounts {
		marker := "  "
		if account == currentUser {
			marker = "→ "
		}
		fmt.Fprintf(os.Stderr, "%s%d. %s\n", marker, i+1, account)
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
	if selectedAccount == currentUser {
		fmt.Fprintf(os.Stderr, "Already using account: %s\n", currentUser)
		return nil
	}

	// Switch to selected account
	fmt.Fprintf(os.Stderr, "Switching to account: %s\n", selectedAccount)
	switchCmd := exec.Command("gh", "auth", "switch", "--user", selectedAccount)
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

	fmt.Fprintf(os.Stderr, "✓ Switched to %s and updated Docker credentials\n", selectedAccount)
	fmt.Fprintf(os.Stderr, "\nPlease retry your Docker command.\n")

	return nil
}

// parseAuthStatus extracts account names from gh auth status output
func parseAuthStatus(output string) []string {
	var accounts []string
	lines := strings.Split(output, "\n")
	
	for _, line := range lines {
		line = strings.TrimSpace(line)
		// Look for lines with "Logged in to github.com as <username>"
		if strings.Contains(line, "Logged in to") && strings.Contains(line, " as ") {
			parts := strings.Split(line, " as ")
			if len(parts) >= 2 {
				username := strings.TrimSpace(strings.Split(parts[1], " ")[0])
				accounts = append(accounts, username)
			}
		}
		// Also look for account names in the format "  ✓ <hostname> (Logged in as <username>)"
		if strings.Contains(line, "(Logged in as ") || strings.Contains(line, "Logged in to github.com account") {
			startIdx := strings.Index(line, " as ")
			if startIdx == -1 {
				continue
			}
			username := line[startIdx+4:]
			endIdx := strings.IndexAny(username, " )")
			if endIdx != -1 {
				username = username[:endIdx]
			}
			username = strings.TrimSpace(username)
			if username != "" && !contains(accounts, username) {
				accounts = append(accounts, username)
			}
		}
	}

	return accounts
}

// contains checks if a string slice contains a value
func contains(slice []string, val string) bool {
	for _, item := range slice {
		if item == val {
			return true
		}
	}
	return false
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
