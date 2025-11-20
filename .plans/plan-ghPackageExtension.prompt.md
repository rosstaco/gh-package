# Plan: Build gh-package GitHub CLI Extension (Final)

A Go-based GitHub CLI extension that seamlessly authenticates Docker to GitHub Container Registry using OAuth tokens from `gh` CLI, validates package access on failures with interactive account switching, and provides transparent Docker CLI pass-through with MCP-specific support.

## Steps

1. **Initialize Go project with dependencies** by creating `go.mod` with `github.com/cli/go-gh/v2` (GitHub CLI libraries), `github.com/docker/cli/cli/config` (Docker config/credential management), creating `main.go` with command structure for `docker` and `mcp` subcommands, and adding `.gitignore` for binaries

2. **Build authentication module** with `ensureDockerAuth()` that always refreshes credentials by calling `auth.TokenForHost("github.com")` and `api.DefaultRESTClient().Get("user")`, then stores via `config.Load().GetCredentialsStore("ghcr.io").Store()` using native credential helpers (osxkeychain/wincred/secretservice)

3. **Implement scope validation and failure recovery** with `validateScopes()` checking `X-OAuth-Scopes` header for `read:packages`/`write:packages`, and `handleDockerFailure()` that parses Docker exit codes, calls GitHub Packages API to validate access, runs `gh auth status` to list accounts, displays numbered account list with interactive prompt, and executes `gh auth switch <account>` on selection

4. **Create Docker CLI router** with `docker` subcommand handler that calls `ensureDockerAuth()`, then uses `exec.Command("docker", args...)` to pass through commands (run/pull/push/build), preserving stdin/stdout/stderr and exit codes for exact Docker CLI compatibility

5. **Add MCP-specific command** with `mcp` subcommand (`gh package docker mcp run <image>`) that validates authentication and scopes upfront, detects stdio/non-interactive context via `!isatty.IsTerminal()`, exits with clear error if unauthenticated (directing to `gh auth refresh`), then runs Docker container with stdio properly connected for MCP protocol

6. **Create build tooling and documentation** with Makefile generating release binaries (`gh-package-darwin-amd64`, `gh-package-darwin-arm64`, `gh-package-linux-amd64`, `gh-package-linux-arm64`, `gh-package-windows-amd64.exe`), comprehensive `README.md` with installation, usage examples for both interactive (`gh package docker run`) and MCP (`gh package docker mcp run`) modes, and troubleshooting section

## Further Considerations

1. **Interactive prompt library**: Use simple `fmt.Scan()` for account selection or import `github.com/AlecAivazis/survey/v2` for better terminal UI with arrow key navigation and validation?

2. **MCP error messaging strategy**: Write errors to stderr (may interfere with stdio protocol) or create a separate log file (e.g., `~/.gh-package/mcp.log`) for debugging MCP server startup issues?

3. **Repo naming**: Keep `ghcli-package-extension` (descriptive) or rename to `gh-package` (matches command name exactly, simpler for users to find/install)?
