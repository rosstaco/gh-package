package main

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/mattn/go-isatty"
)

// handleMCPCommand handles the mcp subcommand for MCP server containers
func handleMCPCommand(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("mcp command requires an image\nUsage: gh package container mcp <image> [args...]")
	}

	image := args[0]
	userArgs := args[1:]

	// Detect if we're in stdio/non-interactive mode
	isStdio := !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd())

	// Validate authentication and scopes upfront (read-only for MCP)
	if err := ensureDockerAuth(false); err != nil {
		if isStdio {
			// In stdio mode, provide clear error without interactive prompt
			fmt.Fprintf(os.Stderr, "ERROR: GitHub authentication required\n")
			fmt.Fprintf(os.Stderr, "Please run: gh auth login\n")
			fmt.Fprintf(os.Stderr, "Then refresh with: gh auth refresh -s read:packages\n")
			os.Exit(1)
		}
		return err
	}

	if err := validateScopes(); err != nil {
		if isStdio {
			// In stdio mode, provide clear error without interactive prompt
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(1)
		}
		return err
	}

	// Build Docker run command for MCP with standard MCP flags
	cmdArgs := []string{
		"run",
		"--rm",             // Remove container after exit
		"-i",               // Keep STDIN open
		"--init",           // Use init process
		"--pull", "always", // Always pull latest image
	}

	// Add the image
	cmdArgs = append(cmdArgs, image)

	// Add user-provided arguments
	cmdArgs = append(cmdArgs, userArgs...)

	// Execute Docker with proper stdio handling
	cmd := exec.Command("docker", cmdArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode := exitErr.ExitCode()

			// In stdio mode, exit immediately without interactive recovery
			if isStdio {
				os.Exit(exitCode)
			}

			// In interactive mode, try recovery
			if err := handleDockerFailure(exitCode); err != nil {
				os.Exit(exitCode)
			}

			return nil
		}
		return fmt.Errorf("failed to execute docker command: %w", err)
	}

	return nil
}
