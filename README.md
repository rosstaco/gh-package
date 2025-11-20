# gh-package

A GitHub CLI extension that seamlessly authenticates Docker to GitHub Container Registry (GHCR) using credentials from `gh` CLI, with automatic failure recovery and MCP protocol support.

## Features

- 🔐 **Automatic GHCR Authentication**: Uses your `gh` CLI token to authenticate Docker with GitHub Container Registry
- 🔄 **Smart Scope Management**: Automatically detects missing permissions and prompts to add `read:packages` or `write:packages` scopes as needed
- 📦 **Transparent Container Pass-through**: Works with any Docker command (pull, push, run, build, etc.)
- 🤖 **MCP Protocol Support**: Simplified command for Model Context Protocol servers with automatic flag configuration
- 💾 **Native Credential Storage**: Uses Docker's native credential helpers (osxkeychain, wincred, secretservice)

## Installation

### Via GitHub CLI (Recommended)

```bash
gh extension install rosstaco/gh-package
```

### From Source

```bash
# Clone the repository
git clone https://github.com/rosstaco/gh-package.git
cd gh-package

# Build and install
make install

# Or manually install as a gh extension
gh extension install .
```

### From Release

```bash
# Download the binary for your platform from the releases page
# https://github.com/rosstaco/gh-package/releases

# Make it executable
chmod +x gh-package-*

# Move to your PATH
mv gh-package-* ~/.local/bin/gh-package
```

## Prerequisites

- [GitHub CLI (`gh`)](https://cli.github.com/) installed
- [Docker](https://www.docker.com/) installed

## Quick Start

1. Authenticate with GitHub CLI (if not already):
```bash
gh auth login
```

2. Use `gh-package` with any container command:
```bash
# The extension will automatically request required scopes (read:packages)
gh package container pull ghcr.io/owner/image:tag

gh package container run -it ghcr.io/owner/image:tag

# For pushing, it will request write:packages scope
gh package container push ghcr.io/owner/image:tag
```

## Usage

### Standard Container Commands

Replace `docker` with `gh package container` for automatic GHCR authentication:

```bash
# Pull a private image
gh package container pull ghcr.io/myorg/private-image:latest

# Run a container
gh package container run -it ghcr.io/myorg/app:v1.0

# Build and push
gh package container build -t ghcr.io/myorg/app:v1.0 .
gh package container push ghcr.io/myorg/app:v1.0

# Any other Docker command works
gh package container images
gh package container ps
```

> **Note**: `gh package docker` is also supported for backward compatibility.

### MCP Server Mode

For Model Context Protocol servers that communicate via stdio:

```bash
# Run an MCP server (automatically adds --rm -i --init --pull always)
gh package container mcp ghcr.io/myorg/mcp-server:latest

# Pass additional arguments to the container
gh package container mcp ghcr.io/myorg/mcp-server:latest --config /path/to/config.json
```

**MCP mode features:**
- **Simplified Syntax**: Just provide the image name
- **Automatic Flags**: Automatically adds `--rm -i --init --pull always`
- **Smart Auth**: Validates authentication and scopes upfront (read-only)
- **Stdio Handling**: Properly connects stdin/stdout for MCP protocol communication

## How It Works

1. **Authentication**: Retrieves your active GitHub token from `gh` CLI
2. **Scope Verification**: Checks if the token has the required scopes (`read:packages` or `write:packages`)
3. **Auto-Login**: Triggers interactive `gh auth login` or `gh auth refresh` if authentication or scopes are missing
4. **Docker Integration**: Stores credentials in Docker's native credential store
5. **Command Execution**: Passes through all arguments to Docker CLI unchanged

## Troubleshooting

### "failed to get GitHub token"

The extension will automatically prompt you to log in. You can also manually authenticate:
```bash
gh auth login
```

### "token missing 'read:packages' scope"

The extension will automatically prompt you to refresh your token. You can also manually refresh:
```bash
gh auth refresh -s read:packages
```

### Docker command fails with "unauthorized"

The extension will automatically:
1. Check your token scopes
2. Prompt to add missing scopes if needed
3. Re-authenticate Docker

### MCP server not starting

For MCP servers, errors are written to stderr. Check:
1. Authentication: `gh auth status`
2. Scopes: `gh auth refresh -s read:packages`
3. Image access: Verify you have access to the GHCR package
4. Docker logs: `docker logs <container-id>`

### Multiple GitHub accounts

If you have multiple GitHub accounts configured in `gh` CLI:
1. The extension uses the currently active account
2. On failures, it shows all accounts and lets you switch
3. Switch manually: `gh auth switch`
4. List accounts: `gh auth status`

## Development

### Building

```bash
# Install dependencies
make deps

# Build for current platform
make build

# Build for all platforms
make build-all

# Run tests
make test

# Clean build artifacts
make clean
```

### Project Structure

```
.
├── main.go       # CLI entry point and command routing
├── auth.go       # GitHub authentication and Docker credential storage
├── docker.go     # Docker command pass-through handler
├── mcp.go        # MCP-specific command handler
├── recovery.go   # Failure detection and account switching
├── go.mod        # Go module dependencies
├── Makefile      # Build automation
└── README.md     # This file
```

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

## License

MIT License - see LICENSE file for details

## Related Projects

- [GitHub CLI](https://cli.github.com/) - Official GitHub command-line tool
- [Docker](https://www.docker.com/) - Container platform
- [Model Context Protocol](https://modelcontextprotocol.io/) - Protocol for AI model context sharing

## Support

- 🐛 [Report bugs](https://github.com/rosstaco/gh-package/issues)
- 💡 [Request features](https://github.com/rosstaco/gh-package/issues)
- 📖 [Documentation](https://github.com/rosstaco/gh-package)
