# Docker Credential Helper for GitHub Container Registry

## Summary

Extend `gh-package` to function as a native Docker credential helper that automatically provides GHCR authentication using GitHub CLI credentials. This enables Docker to seamlessly authenticate with `ghcr.io` without manual `docker login` commands or hardcoded credentials, while maintaining the existing `gh package container` command functionality.

## Goals

- Enable Docker to automatically authenticate with GHCR by using `gh` CLI tokens through the credential helper protocol
- Eliminate the need for users to manually run `docker login ghcr.io` or store credentials in Docker config
- Provide transparent, on-demand authentication when Docker needs GHCR credentials
- Support all Docker operations (pull, push, run, build) through native credential helper integration
- Maintain backward compatibility with existing `gh package container` and `gh package mcp` commands
- Automatically detect and request appropriate scopes (read:packages vs write:packages) based on Docker operations
- Integrate seamlessly with Docker's native credential store chain

## Non-Goals

- Supporting credential storage for non-GHCR registries (focus remains on `ghcr.io` only)
- Replacing existing `gh package container` wrapper functionality (both modes should coexist)
- Implementing credential helper functionality for non-Docker tools
- Managing or storing GitHub tokens independently of `gh` CLI
- Providing a GUI or interactive authentication flow within the credential helper (relies on `gh auth`)
- Supporting Docker credential helper protocol extensions or proprietary features

## Acceptance Criteria

1. **Setup Command**: User runs `gh package setup-credential-helper` to configure Docker integration
   - Command creates `docker-credential-gh-package` symlink in PATH
   - Prompts to update `~/.docker/config.json` with `"credsStore": "gh-package"`
   - Validates `gh` authentication and required scopes
   - `--force` flag skips prompts and applies all changes automatically
   - Command is idempotent and provides clear success/error messages
   - When credential helper invoked with `get` for `ghcr.io`, returns username and token from `gh` CLI
   - When invoked with `store` or `erase`, returns helpful error directing user to `gh auth` commands
   - When invoked with `list`, returns `ghcr.io` with associated username if authenticated

2. **Docker Configuration**: After configuring `~/.docker/config.json` with `"credsStore": "gh-package"`, Docker commands automatically authenticate with GHCR
   - `docker pull ghcr.io/owner/image` succeeds without manual login when `gh` has read:packages scope
   - `docker push ghcr.io/owner/image` succeeds without manual login when `gh` has write:packages scope
   - Authentication failures provide clear instructions to run `gh auth refresh -s read:packages` or `gh auth refresh -s write:packages`

3. **Scope Management**: The credential helper uses progressive scope request strategy
   - Setup command validates `read:packages` scope is present
   - When write operations fail due to missing `write:packages` scope, error message guides user to run `gh auth refresh -s write:packages`
   - Helper validates current token scopes before returning credentials to Docker

4. **Error Handling**: Provides clear, actionable error messages for authentication failures
   - Missing `gh` CLI installation detected and user directed to install
   - Unauthenticated `gh` state detected and user prompted to run `gh auth login`
   - Insufficient scopes detected and user given exact command to add required scopes
   - Network errors distinguished from authentication errors

5. **Backward Compatibility**: Existing `gh package container` and `gh package mcp` commands continue to work unchanged
   - All current command syntax and options remain functional
   - Authentication flow for wrapper commands remains consistent
   - Documentation clearly distinguishes between wrapper mode and credential helper mode

6. **Multi-Architecture Support**: Credential helper binary works across supported platforms
   - Linux (amd64, arm64) credential helper integration verified
   - macOS (amd64, arm64) credential helper integration verified  
   - Windows credential helper integration verified (if applicable)

## Risks & Assumptions

**Assumptions:**
- Users have `gh` CLI installed and accessible in PATH
- Users understand basic Docker configuration concepts or can follow documentation
- The `docker-credential-helpers` Go library API remains stable and compatible
- GitHub token scopes (`read:packages`, `write:packages`) are sufficient for all GHCR operations
- Docker's credential helper protocol specification remains backward compatible

**Risks:**
- **Scope Detection Complexity**: Determining operation type (read vs write) from credential helper context may be challenging since Docker doesn't pass operation metadata to helpers
  - *Mitigation*: May need to prompt for both scopes upfront or provide configuration option
  
- **Token Refresh Race Conditions**: If `gh` token expires mid-operation, Docker may fail without clear recovery path
  - *Mitigation*: Document token refresh workflow and validate token freshness before returning credentials

- **Credential Store Conflicts**: If user has both `credsStore` and `credHelpers` configured for `ghcr.io`, behavior may be ambiguous
  - *Mitigation*: Documentation should clarify priority and recommend single configuration method

- **Binary Naming Collision**: If user already has another `docker-credential-gh-package` binary in PATH
  - *Mitigation*: Clear installation instructions and PATH ordering guidance

- **Performance Overhead**: Each Docker operation triggers helper invocation which calls `gh` CLI, potentially adding latency
  - *Mitigation*: Optimize token retrieval code path; consider in-memory caching with TTL

## Scope Selection Strategy

**Selected Approach**: Progressive scope request (Option B)

**Implementation**:
- Initial authentication requests `read:packages` scope only
- Helper attempts to detect write operations by checking if token has `write:packages` scope when credentials requested
- If write scope missing and operation fails, error message guides user to run `gh auth refresh -s write:packages`
- Helper validates current scopes before returning credentials

**Rationale**: Provides best user experience by not requesting unnecessary permissions upfront. While Docker doesn't indicate operation type to credential helpers, we can check current scopes and provide actionable error messages when write operations fail.

**Trade-offs Accepted**:
- Write operations may fail once before user adds write scope (acceptable given clear error messages)
- Cannot proactively detect write operations, but post-failure guidance is sufficient

## Credential Store Operations Behavior

**Selected Approach**: Return error with guidance (Option B)

**Implementation**:
- `store` operation: Return error message directing user to `gh auth login` for authentication
- `erase` operation: Return error message directing user to `gh auth logout` if they want to remove credentials
- Both operations validate that the serverURL is `ghcr.io` before returning the guidance message
- Error messages are friendly and explain that credentials are managed through `gh` CLI

**Rationale**: Maintains `gh` CLI as the single source of truth for credentials while providing clear user guidance. Silent no-op (Option A) would be confusing when users explicitly run `docker login/logout`, and full implementation (Option C) creates complexity and potential state conflicts.

**Example Error Messages**:
- `store`: "Credentials for ghcr.io are managed by GitHub CLI. Please use 'gh auth login' to authenticate."
- `erase`: "Credentials for ghcr.io are managed by GitHub CLI. Use 'gh auth logout' to remove authentication."

## Installation Method

**Selected Approach**: Setup command with optional force flag (Option C)

**Implementation**:
- After `gh extension install`, output message instructs user to run `gh package setup-credential-helper` to enable Docker integration
- Command `gh package setup-credential-helper` performs interactive setup:
  - Detects Docker installation and configuration
  - Creates symlink: `gh-package` → `docker-credential-gh-package` in appropriate PATH location
  - Checks `~/.docker/config.json` and prompts to add/update `"credsStore": "gh-package"`
  - Validates `gh` authentication and prompts for `read:packages` scope if needed
  - Displays success message with verification steps
- Optional `--force` flag: `gh package setup-credential-helper --force` skips confirmations and applies all changes automatically
- Command is idempotent and safe to re-run

**Rationale**: Interactive setup command provides explicit user control while force flag enables scripted/CI installations. Post-install message ensures discoverability without surprising users with automatic changes.

**Output Messages**:
- Post-install: "✓ gh-package installed! To enable automatic Docker authentication with GHCR, run: gh package setup-credential-helper"
- Setup success: "✓ Docker credential helper configured! Test with: docker pull ghcr.io/owner/image"

## Open Questions

1. **Token Caching**: Should we implement token caching within the credential helper to reduce `gh` CLI invocations?
   - What would be an appropriate cache TTL?
   - How to handle token invalidation or refresh scenarios?

2. **Multiple GitHub Accounts**: How to handle users with multiple GitHub accounts configured in `gh`?
   - Does the credential helper need to support account selection?
   - Should it default to the primary authenticated account from `gh auth status`?

## Testing Strategy

**Approach**: Lightweight

**Rationale**: The credential helper implements a well-defined protocol with simple input/output contracts. Core functionality is straightforward credential retrieval from `gh` CLI, which already has proven stability.

**Focus Areas**:
- Credential helper protocol compliance (store, get, erase, list actions)
- JSON input/output format validation
- `gh` CLI integration and token retrieval
- Error message clarity and actionability
- Binary detection and mode switching (credential helper vs wrapper command)

**Excluded**:
- Extensive mocking of Docker daemon
- End-to-end tests requiring real GHCR registry access
- Performance benchmarking under load
- Token expiration edge cases (rely on `gh` CLI behavior)

**Mock Usage**: Liberal mocking allowed

**Mock Policy**: Any component may be mocked when beneficial for test isolation, speed, or clarity. Mocks are encouraged for `gh` CLI interactions, GitHub API calls, and Docker config file operations.

## Clarifications

### Session 2025-11-20

**Q1: Testing Approach**
- Answer: B (Lightweight)
- Rationale: User selected lightweight testing approach focusing on core functionality validation

**Q2: Mock Usage Policy**
- Answer: C (Allow liberal mocking)
- Rationale: User prefers flexibility to mock any component for better test isolation and maintainability

**Q3: Scope Selection Strategy**
- Answer: B (Progressive scope request)
- Rationale: User prefers starting with read-only scope and guiding users to add write scope when needed, optimizing for best UX despite Docker protocol limitations

**Q4: Store/Erase Operations Behavior**
- Answer: B (Return error with guidance)
- Rationale: User prefers clear error messages directing users to `gh auth` commands, maintaining `gh` CLI as single source of truth while avoiding silent failures

**Q5: Installation Method**
- Answer: C (Setup command with force flag)
- Rationale: User changed to prefer explicit setup command `gh package setup-credential-helper` with interactive prompts, plus `--force` flag for automated installs, providing control while ensuring discoverability through post-install message