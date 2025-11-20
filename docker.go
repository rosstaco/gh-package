package main

import (
	"fmt"
	"os"
	"os/exec"
)

// handleDockerCommand handles the docker subcommand with pass-through to Docker CLI
func handleDockerCommand(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("container command requires arguments\nUsage: gh package container <command> [args...]")
	}

	// Determine required scopes based on the docker command
	requiresWrite := len(args) > 0 && (args[0] == "push" || args[0] == "build")

	// Ensure Docker authentication before running command
	fmt.Fprintf(os.Stderr, "🔐 Authenticating with GitHub Container Registry...\n")
	if err := ensureDockerAuth(requiresWrite); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "✓ Authentication successful\n\n")

	// Pass through to Docker CLI
	cmd := exec.Command("docker", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		// Check if it's an exit error
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode := exitErr.ExitCode()
			
			// Try to handle the failure with account switching
			if err := handleDockerFailure(exitCode); err != nil {
				// If handling fails or user doesn't switch, exit with original code
				os.Exit(exitCode)
			}
			
			// User switched accounts, suggest retry
			return nil
		}
		return fmt.Errorf("failed to execute docker command: %w", err)
	}

	return nil
}
