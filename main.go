package main

import (
	"fmt"
	"os"
)

var Version = "dev"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	command := os.Args[1]

	switch command {
	case "container", "docker": // docker is deprecated but kept for backward compatibility
		// Check if the subcommand is "mcp"
		if len(os.Args) > 2 && os.Args[2] == "mcp" {
			if err := handleMCPCommand(os.Args[3:]); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
		} else {
			if err := handleDockerCommand(os.Args[2:]); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
		}
	case "mcp":
		if err := handleMCPCommand(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", command)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, "gh-package %s - GitHub Container Registry authentication for containers\n\n", Version)
	fmt.Fprintf(os.Stderr, `Usage:
  gh package container <command> [args...]      Run container commands with automatic GHCR authentication
  gh package container mcp <image> [args...]    Run MCP server with automatic flags (--rm -i --init --pull always)

Examples:
  gh package container pull ghcr.io/owner/image:tag
  gh package container run -it ghcr.io/owner/image:tag
  gh package container mcp ghcr.io/owner/mcp-server:latest

For more information, see: https://github.com/rosstaco/gh-package
`)
}

// handleDockerCommand is implemented in docker.go
// handleMCPCommand is implemented in mcp.go
