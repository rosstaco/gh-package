# Docker Credential Helper Implementation Plan

**Plan Version**: 1.0.0  
**Created**: 2025-11-20  
**Spec**: [./credential-helper-spec.md](./credential-helper-spec.md)  
**Status**: DRAFT

---

## Table of Contents

1. [Executive Summary](#executive-summary)
2. [Technical Context](#technical-context)
3. [Critical Research Findings](#critical-research-findings)
4. [Testing Philosophy](#testing-philosophy)
5. [Implementation Phases](#implementation-phases)
   - [Phase 1: Credential Helper Interface](#phase-1-credential-helper-interface)
   - [Phase 2: Binary Mode Detection](#phase-2-binary-mode-detection)
   - [Phase 3: Setup Command Implementation](#phase-3-setup-command-implementation)
   - [Phase 4: Integration and Documentation](#phase-4-integration-and-documentation)
6. [Cross-Cutting Concerns](#cross-cutting-concerns)
7. [Progress Tracking](#progress-tracking)
8. [Change Footnotes Ledger](#change-footnotes-ledger)

---

## Executive Summary

**Problem**: Users must manually run `docker login ghcr.io` or manage credentials in Docker config files to authenticate with GitHub Container Registry, creating friction and security risks from stored credentials.

**Solution**:
- Implement Docker credential helper protocol in existing `gh-package` binary
- Add automatic mode detection (credential helper vs wrapper command)
- Create `setup-credential-helper` command for easy configuration
- Leverage existing `gh` CLI token infrastructure
- Provide progressive scope request (read → write as needed)

**Expected Outcomes**:
- Zero manual credential entry for GHCR operations
- Seamless integration with all Docker commands
- Reduced security risk (tokens managed by `gh` CLI)
- Backward compatibility with existing wrapper commands

**Success Metrics**:
- Setup command completes in < 30 seconds
- Credential retrieval adds < 100ms latency to Docker operations
- 100% backward compatibility with existing commands
- Clear error messages guide users to resolution

---

## Technical Context

### Current System State

**Existing Architecture**:
```
/workspaces/gh-package/
├── main.go          # Entry point with command routing
├── auth.go          # GitHub auth + Docker credential storage
├── docker.go        # Docker CLI pass-through
├── mcp.go          # MCP server handling
├── recovery.go      # Failure detection + account switching
├── go.mod          # Dependencies (includes docker-credential-helpers v0.9.3)
└── Makefile        # Build automation
```

**Current Flow**:
1. User runs `gh package container <cmd>`
2. `ensureDockerAuth()` retrieves `gh` token
3. Stores credentials in Docker's native credential store
4. Passes command to Docker CLI

**Key Dependencies**:
- `github.com/cli/go-gh/v2` - GitHub CLI API access
- `github.com/docker/cli` - Docker config management
- `github.com/docker/docker-credential-helpers v0.9.3` - Credential helper library (already in go.mod)

### Integration Requirements

**New Integration Points**:
- Binary must detect invocation name (`gh-package` vs `docker-credential-gh-package`)
- Implement `credentials.Helper` interface from docker-credential-helpers
- Add command routing for `setup-credential-helper` subcommand
- Create symlink management logic

**Preserved Interfaces**:
- Existing `gh package container` commands unchanged
- `gh package mcp` functionality preserved
- All existing authentication flows continue working

### Constraints and Limitations

**Technical Constraints**:
- Docker credential helper protocol provides no operation context (read vs write)
- Helpers receive only: `get`, `store`, `erase`, `list` actions
- Cannot distinguish pull from push at credential request time
- Must work across macOS, Linux, Windows with different PATH conventions

**Design Constraints**:
- Single binary serves dual purpose (wrapper + credential helper)
- No breaking changes to existing commands
- Must maintain `gh` CLI as single source of truth
- Cannot modify Docker's core behavior

### Assumptions

1. **Binary Naming**: Docker discovers helpers by name (`docker-credential-*`)
2. **PATH Access**: User's PATH includes location where symlink will be created
3. **Docker Config**: Users have `~/.docker/config.json` or it can be created
4. **gh CLI Stability**: `auth.TokenForHost()` API remains stable
5. **Scope Sufficiency**: `read:packages` and `write:packages` cover all GHCR operations

---

## Critical Research Findings

### 🚨 Critical Discovery 1: Credential Helper Binary Naming

**Problem**: Docker credential helpers must follow strict naming convention `docker-credential-<suffix>` for Docker to discover and invoke them.

**Root Cause**: Docker's credential helper discovery mechanism searches PATH for binaries matching this pattern and extracts the suffix to match against `credsStore` configuration.

**Solution**: Create symlink from `gh-package` binary to `docker-credential-gh-package`. The same binary handles both wrapper commands and credential helper protocol based on invocation name.

**Example**:
```bash
# ❌ WRONG - Docker cannot find helper
~/.docker/config.json: {"credsStore": "gh-package"}
Binary name: gh-package
Result: Docker error "credentials store not initialized"

# ✅ CORRECT - Docker finds helper
~/.docker/config.json: {"credsStore": "gh-package"}  
Symlink: docker-credential-gh-package -> gh-package
Result: Docker invokes via symlink
```

**Impact**: Must implement binary name detection in `main.go` to route to credential helper logic vs wrapper command logic.

---

### 🚨 Critical Discovery 2: Credential Helper stdin/stdout Protocol

**Problem**: Docker credential helpers communicate exclusively via stdin (input) and stdout (JSON output). Any logging to stdout breaks the protocol.

**Root Cause**: Docker parses stdout as JSON response. Extra output causes JSON decode errors and credential retrieval failures.

**Solution**: 
- All logging must go to stderr
- stdout reserved for JSON responses only
- Use `fmt.Fprintf(os.Stderr, ...)` for all status messages
- Validate JSON encoding before writing to stdout

**Example**:
```go
// ❌ WRONG - Breaks credential helper protocol
func (h *GHPackageHelper) Get(serverURL string) (string, string, error) {
    fmt.Println("Retrieving credentials...")  // stdout corruption
    username, token := getCredentials()
    return username, token, nil
}

// ✅ CORRECT - Proper protocol compliance
func (h *GHPackageHelper) Get(serverURL string) (string, string, error) {
    fmt.Fprintf(os.Stderr, "Retrieving credentials...\n")  // stderr logging
    username, token := getCredentials()
    // Docker reads stdout for credentials.Serve() JSON response
    return username, token, nil
}
```

**Impact**: Existing auth functions that print to stdout must be audited and modified for credential helper mode.

---

### 🚨 Critical Discovery 3: Store/Erase Operations in Read-Only Helpers

**Problem**: Docker always calls `store` when user runs `docker login <registry>` and `erase` on `docker logout <registry>`, even if credentials are managed externally.

**Root Cause**: Docker credential helper protocol is designed for bidirectional credential storage, but `gh` CLI is our single source of truth (read-only from Docker's perspective).

**Solution**: Implement `store` and `erase` to return friendly errors directing users to `gh auth` commands, not crash or silently fail.

**Example**:
```go
// ❌ WRONG - Silent no-op confuses users
func (h *GHPackageHelper) Add(creds *credentials.Credentials) error {
    return nil  // User doesn't know why docker login didn't work
}

// ✅ CORRECT - Clear guidance
func (h *GHPackageHelper) Add(creds *credentials.Credentials) error {
    if creds.ServerURL != "ghcr.io" {
        return fmt.Errorf("only ghcr.io is supported")
    }
    return fmt.Errorf("credentials for ghcr.io are managed by GitHub CLI\nPlease use 'gh auth login' to authenticate")
}
```

**Impact**: Must implement all four Helper interface methods (`Add`, `Delete`, `Get`, `List`) even though only `Get` and `List` perform actual operations.

---

### 🚨 Critical Discovery 4: Progressive Scope Detection Limitation

**Problem**: Docker doesn't pass operation context (pull vs push) to credential helpers, making it impossible to determine required scope at credential request time.

**Root Cause**: Credential helper protocol predates fine-grained permission models. Docker just asks for "credentials for registry X" without operation context.

**Solution**: Check current token scopes during `Get`, return credentials regardless, rely on Docker/GitHub to reject insufficient permissions with clear error messages guiding users to `gh auth refresh -s write:packages`.

**Example**:
```go
// ❌ WRONG - Cannot determine intent from context
func (h *GHPackageHelper) Get(serverURL string) (string, string, error) {
    // No way to know if this is for pull or push!
    if isWriteOperation() {  // This function doesn't exist
        ensureScope("write:packages")
    }
}

// ✅ CORRECT - Return credentials, validate scopes exist, let operation fail with clear guidance
func (h *GHPackageHelper) Get(serverURL string) (string, string, error) {
    token, _ := auth.TokenForHost("github.com")
    scopes := getTokenScopes(token)
    
    // Check if at least read:packages exists
    if !hasScope(scopes, "read:packages") {
        return "", "", fmt.Errorf("token missing 'read:packages' scope\nRun: gh auth refresh -s read:packages")
    }
    
    // For write operations, Docker will fail with 403, error message guides user
    return username, token, nil
}
```

**Impact**: Setup command should validate `read:packages` scope upfront, but write operations may fail once before user adds scope.

---

### 🚨 Critical Discovery 5: Docker Config File Location Variability

**Problem**: Docker config file location varies by platform and can be overridden by `DOCKER_CONFIG` environment variable.

**Root Cause**: Docker supports multiple configuration paths for different use cases (user-level, system-level, custom).

**Solution**: Use `github.com/docker/cli/cli/config` package's `config.Dir()` function which handles all platform-specific logic and environment variable detection.

**Example**:
```go
// ❌ WRONG - Hardcoded path fails on non-standard setups
configPath := filepath.Join(os.Getenv("HOME"), ".docker", "config.json")
data, _ := os.ReadFile(configPath)

// ✅ CORRECT - Uses Docker's official config detection
import "github.com/docker/cli/cli/config"

cfg, err := config.Load(config.Dir())  // Handles all platform logic
if err != nil {
    return fmt.Errorf("failed to load Docker config: %w", err)
}
// Now cfg.Filename contains actual config location
```

**Impact**: Setup command must use `config.Load()` to find correct config location for prompting user about modifications.

---

## Testing Philosophy

### Testing Approach

**Selected Approach**: Lightweight (from spec)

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

### Mock Usage Policy

**Policy**: Liberal mocking allowed (from spec)

**Rationale**: Any component may be mocked when beneficial for test isolation, speed, or clarity. Mocks are encouraged for `gh` CLI interactions, GitHub API calls, and Docker config file operations.

**Mock Guidelines**:
- Mock `auth.TokenForHost()` for predictable token values
- Mock `api.DefaultRESTClient()` for GitHub API responses
- Mock `exec.Command()` for external process invocations
- Mock `os.Stat()` / `os.Symlink()` for filesystem operations
- Use real JSON encoding/decoding (no need to mock stdlib)

### Test Documentation

When tests are written, each test must include:
```go
/*
Purpose: [what truth this test proves]
Quality Contribution: [how this prevents bugs]
Acceptance Criteria: [measurable assertions]
*/
```

---

## Implementation Phases

### Phase 1: Credential Helper Interface

**Objective**: Implement the core `credentials.Helper` interface and credential retrieval logic for GHCR.

**Deliverables**:
- `helper.go` file with `GHPackageHelper` struct implementing `credentials.Helper`
- Integration with existing `auth.go` functions
- Smoke tests validating protocol compliance

**Dependencies**: None (foundational phase)

**Risks**:

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| Breaking existing auth flow | Low | High | Reuse existing `auth.go` functions unchanged |
| stdout/stderr confusion | Medium | High | Strict separation enforced via code review |
| Scope validation complexity | Medium | Medium | Start with read-only validation, iterate |

#### Tasks

| #   | Status | Task | Success Criteria | Log | Notes |
|-----|--------|------|------------------|-----|-------|
| 1.1 | [ ] | Create `helper.go` with `GHPackageHelper` struct | File exists with struct definition and empty interface methods | - | |
| 1.2 | [ ] | Implement `Get(serverURL string)` method | Returns username/token from `gh` CLI for `ghcr.io`, validates `read:packages` scope | - | Reuse `auth.TokenForHost()` and `getCurrentUser()` |
| 1.3 | [ ] | Implement `List()` method | Returns `map[string]string` with `ghcr.io` entry if authenticated | - | Check `auth.TokenForHost() != ""` |
| 1.4 | [ ] | Implement `Add(*Credentials)` method | Returns error with `gh auth login` guidance for `ghcr.io` | - | Validates serverURL is `ghcr.io` |
| 1.5 | [ ] | Implement `Delete(serverURL string)` method | Returns error with `gh auth logout` guidance for `ghcr.io` | - | Validates serverURL is `ghcr.io` |
| 1.6 | [ ] | Write smoke test for `Get()` with mocked token | Test passes with mocked `auth.TokenForHost()` returning test credentials | - | Mock `gh` CLI calls |
| 1.7 | [ ] | Write smoke test for `List()` | Test returns `ghcr.io` when authenticated, empty when not | - | Mock authentication state |
| 1.8 | [ ] | Write smoke test for `Add()` error message | Test validates error message contains `gh auth login` | - | Verify error guidance clarity |

#### Test Examples

```go
package main

import (
    "testing"
    "github.com/docker/docker-credential-helpers/credentials"
)

func TestGHPackageHelper_Get(t *testing.T) {
    /*
    Purpose: Proves helper retrieves correct credentials from gh CLI for ghcr.io
    Quality Contribution: Prevents credential retrieval failures
    Acceptance Criteria:
    - Returns username from gh auth status
    - Returns token from gh auth token
    - Validates read:packages scope exists
    */
    
    // Mock gh CLI responses
    mockToken := "ghp_test123"
    mockUsername := "testuser"
    
    helper := &GHPackageHelper{
        tokenFunc: func(host string) (string, string) {
            return mockToken, "oauth_token"
        },
        userFunc: func() (string, error) {
            return mockUsername, nil
        },
    }
    
    username, secret, err := helper.Get("ghcr.io")
    
    if err != nil {
        t.Fatalf("Get() failed: %v", err)
    }
    if username != mockUsername {
        t.Errorf("expected username %q, got %q", mockUsername, username)
    }
    if secret != mockToken {
        t.Errorf("expected token %q, got %q", mockToken, secret)
    }
}

func TestGHPackageHelper_Add_ReturnsGuidance(t *testing.T) {
    /*
    Purpose: Ensures store operation provides clear user guidance
    Quality Contribution: Prevents user confusion about credential management
    Acceptance Criteria: Error message contains "gh auth login"
    */
    
    helper := &GHPackageHelper{}
    creds := &credentials.Credentials{
        ServerURL: "ghcr.io",
        Username:  "testuser",
        Secret:    "token123",
    }
    
    err := helper.Add(creds)
    
    if err == nil {
        t.Fatal("expected error, got nil")
    }
    if !strings.Contains(err.Error(), "gh auth login") {
        t.Errorf("error should mention gh auth login, got: %v", err)
    }
}

func TestGHPackageHelper_List_WhenAuthenticated(t *testing.T) {
    /*
    Purpose: Verifies list operation returns ghcr.io when authenticated
    Quality Contribution: Enables Docker to discover available registries
    Acceptance Criteria: Returns map with ghcr.io entry
    */
    
    helper := &GHPackageHelper{
        tokenFunc: func(host string) (string, string) {
            return "ghp_test123", "oauth_token"
        },
        userFunc: func() (string, error) {
            return "testuser", nil
        },
    }
    
    auths, err := helper.List()
    
    if err != nil {
        t.Fatalf("List() failed: %v", err)
    }
    if len(auths) != 1 {
        t.Fatalf("expected 1 auth, got %d", len(auths))
    }
    if username, ok := auths["ghcr.io"]; !ok || username != "testuser" {
        t.Errorf("expected ghcr.io -> testuser, got %v", auths)
    }
}
```

#### Non-Happy-Path Coverage
- [ ] `Get()` handles missing `gh` token
- [ ] `Get()` handles missing scopes
- [ ] `Get()` handles non-ghcr.io serverURL
- [ ] `Add()` handles non-ghcr.io serverURL
- [ ] `Delete()` handles non-ghcr.io serverURL
- [ ] `List()` handles unauthenticated state

#### Acceptance Criteria
- [ ] All 8 tasks completed
- [ ] Smoke tests passing (3+ tests)
- [ ] No stdout output in helper methods (only stderr)
- [ ] Error messages contain actionable guidance
- [ ] Reuses existing `auth.go` functions without modification

---

### Phase 2: Binary Mode Detection

**Objective**: Detect invocation method (wrapper command vs credential helper) and route to appropriate logic.

**Deliverables**:
- Mode detection logic in `main.go`
- Credential helper entry point routing
- Test validation for both modes

**Dependencies**: Phase 1 complete

**Risks**:

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| Breaking existing CLI | Low | High | Extensive backward compatibility testing |
| Symlink detection edge cases | Medium | Medium | Comprehensive testing across platforms |
| Args parsing confusion | Low | Medium | Clear separation of command parsing logic |

#### Tasks

| #   | Status | Task | Success Criteria | Log | Notes |
|-----|--------|------|------------------|-----|-------|
| 2.1 | [ ] | Add `isCredentialHelper()` function | Returns true when binary name starts with `docker-credential-` | - | Use `os.Args[0]` and `filepath.Base()` |
| 2.2 | [ ] | Add credential helper routing in `main()` | Calls `credentials.Serve(helper)` when in credential helper mode | - | Must happen before arg parsing |
| 2.3 | [ ] | Preserve existing command routing | Wrapper commands work unchanged when not in helper mode | - | Test `gh package container`, `gh package mcp` |
| 2.4 | [ ] | Write test for mode detection with symlink name | Test validates `docker-credential-gh-package` triggers helper mode | - | Mock `os.Args[0]` |
| 2.5 | [ ] | Write test for mode detection with normal name | Test validates `gh-package` triggers wrapper mode | - | Mock `os.Args[0]` |
| 2.6 | [ ] | Write integration test for wrapper mode | Existing commands execute without errors | - | Run actual `gh package container --help` |

#### Test Examples

```go
func TestIsCredentialHelper(t *testing.T) {
    /*
    Purpose: Proves binary correctly detects credential helper invocation
    Quality Contribution: Prevents mode detection failures causing wrong behavior
    Acceptance Criteria:
    - Returns true for "docker-credential-*" names
    - Returns false for other names
    */
    
    tests := []struct {
        name     string
        arg0     string
        expected bool
    }{
        {"symlink name", "/usr/local/bin/docker-credential-gh-package", true},
        {"wrapper name", "/usr/local/bin/gh-package", false},
        {"relative symlink", "./docker-credential-gh-package", true},
        {"full path wrapper", "/home/user/.local/bin/gh-package", false},
    }
    
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            result := isCredentialHelper(tt.arg0)
            if result != tt.expected {
                t.Errorf("isCredentialHelper(%q) = %v, want %v", 
                    tt.arg0, result, tt.expected)
            }
        })
    }
}

func TestMainRouting_CredentialHelperMode(t *testing.T) {
    /*
    Purpose: Ensures main() routes to credentials.Serve() in helper mode
    Quality Contribution: Prevents Docker credential requests from failing
    Acceptance Criteria: credentials.Serve() called with GHPackageHelper
    */
    
    // This test would require refactoring main() to be testable
    // Alternative: integration test invoking binary with symlink name
}

func TestMainRouting_WrapperMode(t *testing.T) {
    /*
    Purpose: Ensures existing commands work unchanged
    Quality Contribution: Maintains backward compatibility
    Acceptance Criteria: Wrapper commands execute without errors
    */
    
    // Integration test: run binary with wrapper command
    // Verify it doesn't enter credential helper mode
}
```

#### Non-Happy-Path Coverage
- [ ] Binary name without path separators handled
- [ ] Empty `os.Args[0]` handled gracefully
- [ ] Unusual binary names (spaces, special chars) handled
- [ ] Mode detection consistent across platforms

#### Acceptance Criteria
- [ ] All 6 tasks completed
- [ ] Mode detection tests passing
- [ ] Existing wrapper commands work identically
- [ ] Credential helper mode routes to `credentials.Serve()`
- [ ] No breaking changes to existing functionality

---

### Phase 3: Setup Command Implementation

**Objective**: Create interactive `setup-credential-helper` command for easy configuration.

**Deliverables**:
- New command handler for `setup-credential-helper`
- Docker config detection and modification
- Symlink creation logic
- Scope validation and prompts

**Dependencies**: Phase 1 and Phase 2 complete

**Risks**:

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| File permission issues | High | Medium | Clear error messages, check permissions upfront |
| Docker config corruption | Low | High | Backup config before modification, atomic writes |
| PATH detection failures | Medium | Medium | Support multiple common locations, prompt for manual path |
| Platform-specific symlink issues | Medium | Medium | Test on all platforms, document platform differences |

#### Tasks

| #   | Status | Task | Success Criteria | Log | Notes |
|-----|--------|------|------------------|-----|-------|
| 3.1 | [ ] | Create `setup.go` with `handleSetupCommand()` | Function exists and is called from `main()` for `setup-credential-helper` | - | |
| 3.2 | [ ] | Implement Docker installation detection | Validates `docker` command exists in PATH | - | Use `exec.LookPath("docker")` |
| 3.3 | [ ] | Implement binary path detection | Finds current binary location via `os.Executable()` | - | Resolve symlinks to get real path |
| 3.4 | [ ] | Implement symlink creation logic | Creates `docker-credential-gh-package` symlink in target directory | - | Support `~/.local/bin`, `/usr/local/bin` |
| 3.5 | [ ] | Implement Docker config loading | Uses `config.Load(config.Dir())` to read config | - | Create config if doesn't exist |
| 3.6 | [ ] | Implement config modification with prompt | Prompts user, updates `credsStore` to `gh-package`, saves atomically | - | Skip prompt with `--force` flag |
| 3.7 | [ ] | Implement scope validation | Checks for `read:packages` scope via `hasRequiredScopes()` | - | Reuse existing `auth.go` function |
| 3.8 | [ ] | Add `--force` flag support | Skips all prompts when flag present | - | Use flag parsing library or simple arg check |
| 3.9 | [ ] | Implement success/error messaging | Displays clear messages with next steps | - | Show test command: `docker pull ghcr.io/...` |
| 3.10 | [ ] | Write test for symlink creation | Test validates symlink points to correct binary | - | Use temp directory for test |
| 3.11 | [ ] | Write test for config modification | Test validates `credsStore` set correctly | - | Mock config file |
| 3.12 | [ ] | Write test for idempotency | Running setup twice produces same result | - | Verify no errors on second run |

#### Test Examples

```go
func TestSetupCommand_CreatesSymlink(t *testing.T) {
    /*
    Purpose: Validates symlink creation logic
    Quality Contribution: Ensures Docker can discover credential helper
    Acceptance Criteria: Symlink exists and points to correct binary
    */
    
    tempDir := t.TempDir()
    binaryPath := filepath.Join(tempDir, "gh-package")
    symlinkPath := filepath.Join(tempDir, "docker-credential-gh-package")
    
    // Create fake binary
    os.WriteFile(binaryPath, []byte("#!/bin/bash\necho test"), 0755)
    
    err := createSymlink(binaryPath, symlinkPath)
    if err != nil {
        t.Fatalf("createSymlink failed: %v", err)
    }
    
    // Verify symlink exists
    linkDest, err := os.Readlink(symlinkPath)
    if err != nil {
        t.Fatalf("readlink failed: %v", err)
    }
    if linkDest != binaryPath {
        t.Errorf("symlink points to %q, want %q", linkDest, binaryPath)
    }
}

func TestSetupCommand_UpdatesDockerConfig(t *testing.T) {
    /*
    Purpose: Validates Docker config modification
    Quality Contribution: Ensures Docker uses correct credential store
    Acceptance Criteria: config.json contains credsStore: gh-package
    */
    
    tempDir := t.TempDir()
    configPath := filepath.Join(tempDir, "config.json")
    
    // Create initial config
    initialConfig := `{"auths": {}}`
    os.WriteFile(configPath, []byte(initialConfig), 0644)
    
    err := updateDockerConfig(configPath, "gh-package")
    if err != nil {
        t.Fatalf("updateDockerConfig failed: %v", err)
    }
    
    // Verify config updated
    data, _ := os.ReadFile(configPath)
    if !strings.Contains(string(data), `"credsStore":"gh-package"`) {
        t.Errorf("config doesn't contain credsStore, got: %s", data)
    }
}

func TestSetupCommand_Idempotent(t *testing.T) {
    /*
    Purpose: Ensures setup can be run multiple times safely
    Quality Contribution: Prevents errors when user re-runs setup
    Acceptance Criteria: Second run succeeds with no changes
    */
    
    tempDir := t.TempDir()
    
    // Run setup twice
    err1 := runSetup(tempDir, false) // force=false
    err2 := runSetup(tempDir, false)
    
    if err1 != nil {
        t.Fatalf("first setup failed: %v", err1)
    }
    if err2 != nil {
        t.Fatalf("second setup failed: %v", err2)
    }
}
```

#### Non-Happy-Path Coverage
- [ ] Docker not installed handled gracefully
- [ ] No write permission for symlink directory
- [ ] Docker config file corrupted/invalid JSON
- [ ] `gh` not authenticated state detected
- [ ] Missing `read:packages` scope detected and guided
- [ ] Symlink already exists (no error)
- [ ] Config already has `credsStore` set (no overwrite warning)

#### Acceptance Criteria
- [ ] All 12 tasks completed
- [ ] Tests passing (3+ tests)
- [ ] Setup command works interactively
- [ ] `--force` flag skips all prompts
- [ ] Command is idempotent (safe to re-run)
- [ ] Clear error messages for all failure scenarios
- [ ] Success message includes test command

---

### Phase 4: Integration and Documentation

**Objective**: Integrate all components, update documentation, and validate end-to-end functionality.

**Deliverables**:
- Updated `main.go` with complete routing
- Updated `README.md` with credential helper documentation
- Post-install hook displaying setup instructions
- Cross-platform validation

**Dependencies**: Phases 1, 2, and 3 complete

**Risks**:

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| Documentation drift | Medium | Low | Review docs against implementation |
| Platform-specific issues | High | Medium | Test on macOS, Linux, Windows |
| User confusion about modes | Medium | Medium | Clear documentation distinguishing modes |

#### Tasks

| #   | Status | Task | Success Criteria | Log | Notes |
|-----|--------|------|------------------|-----|-------|
| 4.1 | [ ] | Update `main.go` with setup command routing | `setup-credential-helper` command invokes `handleSetupCommand()` | - | |
| 4.2 | [ ] | Update `printUsage()` to include setup command | Help text shows `setup-credential-helper` usage | - | |
| 4.3 | [ ] | Add post-install message in extension manifest | After `gh extension install`, message shows setup instructions | - | May require `.github/` directory changes |
| 4.4 | [ ] | Update README.md with credential helper section | New section explains credential helper mode and setup | - | Include both modes clearly |
| 4.5 | [ ] | Add troubleshooting section to README | Common credential helper issues documented | - | Include scope errors, permission errors |
| 4.6 | [ ] | Run manual validation on macOS | Setup and credential retrieval work end-to-end | - | Test both Intel and ARM |
| 4.7 | [ ] | Run manual validation on Linux | Setup and credential retrieval work end-to-end | - | Test both amd64 and arm64 |
| 4.8 | [ ] | Run manual validation on Windows | Setup and credential retrieval work end-to-end | - | Test symlink alternatives if needed |
| 4.9 | [ ] | Validate backward compatibility | Existing wrapper commands work unchanged | - | Test `gh package container pull` |
| 4.10 | [ ] | Update Makefile if needed | Build process includes any new files | - | Verify `make build` includes `helper.go`, `setup.go` |

#### Manual Validation Checklist

```markdown
## End-to-End Validation

For each platform (macOS, Linux, Windows):

1. **Installation**:
   - [ ] `gh extension install rosstaco/gh-package` succeeds
   - [ ] Post-install message displayed
   - [ ] Binary in PATH

2. **Setup Command**:
   - [ ] `gh package setup-credential-helper` runs
   - [ ] Prompts for Docker config update
   - [ ] Creates symlink successfully
   - [ ] Validates `gh` authentication
   - [ ] Success message displayed

3. **Credential Helper Mode**:
   - [ ] `docker pull ghcr.io/owner/private-image` works without manual login
   - [ ] `docker push ghcr.io/owner/image` works with write scope
   - [ ] `docker login ghcr.io` shows guidance message
   - [ ] `docker logout ghcr.io` shows guidance message

4. **Wrapper Mode (Backward Compatibility)**:
   - [ ] `gh package container pull ghcr.io/owner/image` works
   - [ ] `gh package container push ghcr.io/owner/image` works
   - [ ] `gh package mcp ghcr.io/owner/mcp-server` works

5. **Error Scenarios**:
   - [ ] Missing `read:packages` scope shows clear error
   - [ ] Missing `write:packages` scope shows clear error
   - [ ] Unauthenticated `gh` shows clear error
   - [ ] Non-ghcr.io registry shows clear error
```

#### Documentation Structure

```markdown
## README.md Updates

### New Section: Credential Helper Mode

#### What is Credential Helper Mode?

[Explain Docker credential helpers]

#### Setup

```bash
# One-time setup after installing extension
gh package setup-credential-helper

# Or with force flag for automation
gh package setup-credential-helper --force
```

#### How It Works

[Explain Docker invokes helper, helper gets token from gh CLI]

#### Troubleshooting

**Error: "token missing 'read:packages' scope"**
```bash
gh auth refresh -s read:packages
```

**Error: "token missing 'write:packages' scope"**
```bash
gh auth refresh -s write:packages
```

[Additional troubleshooting items]

### Updated Section: Usage

Now includes both modes:
- **Wrapper Mode**: `gh package container <cmd>`
- **Credential Helper Mode**: Direct `docker` commands work automatically
```

#### Non-Happy-Path Coverage
- [ ] Setup command with no Docker installed
- [ ] Setup command with no write permission
- [ ] Helper invoked for non-ghcr.io registry
- [ ] Helper invoked when `gh` not authenticated
- [ ] Wrapper commands when helper mode configured

#### Acceptance Criteria
- [ ] All 10 tasks completed
- [ ] Manual validation passed on all platforms
- [ ] Documentation complete and accurate
- [ ] Backward compatibility confirmed
- [ ] Post-install message instructs users clearly
- [ ] No regression in existing functionality

---

## Cross-Cutting Concerns

### Security Considerations

**Input Validation**:
- Validate serverURL is exactly `ghcr.io` in all helper methods
- Sanitize error messages to avoid token leakage
- Use `os.O_EXCL` flag when creating config files to prevent race conditions

**Token Handling**:
- Never log tokens to stdout/stderr
- Never write tokens to temporary files
- Rely on `gh` CLI's secure token storage
- Tokens only in memory during credential requests

**Scope Management**:
- Always validate minimum scope (`read:packages`) exists
- Provide exact commands for users to add scopes
- Never attempt to auto-elevate scopes without user interaction

### Observability

**Logging Strategy**:
- All status messages to stderr only (never stdout in helper mode)
- Use consistent format: `[gh-package] message`
- Log mode detection for troubleshooting: `Running in credential helper mode`
- Log credential requests: `Retrieving GHCR credentials for Docker`

**Error Tracking**:
- Wrap errors with context: `fmt.Errorf("failed to load Docker config: %w", err)`
- Include next-step guidance in all user-facing errors
- Distinguish between transient (network) and permanent (auth) errors

**Success Indicators**:
- Setup command: `✓ Docker credential helper configured!`
- Credential retrieval: `✓ Authentication successful` (stderr only in wrapper mode)
- Symlink creation: `✓ Created symlink: /path/to/docker-credential-gh-package`

---

## Progress Tracking

### Phase Completion Checklist

- [ ] Phase 1: Credential Helper Interface - NOT STARTED
  - 8 tasks, 3 tests minimum
  
- [ ] Phase 2: Binary Mode Detection - NOT STARTED
  - 6 tasks, 3 tests minimum
  
- [ ] Phase 3: Setup Command Implementation - NOT STARTED
  - 12 tasks, 3 tests minimum
  
- [ ] Phase 4: Integration and Documentation - NOT STARTED
  - 10 tasks, manual validation

### STOP Rule

**IMPORTANT**: This plan must be validated before creating phase tasks.

**Next Steps**:
1. Run `/plan-4-complete-the-plan` to validate readiness
2. Only proceed to `/plan-5-phase-tasks-and-brief` after validation passes
3. Phase tasks will be created in `docs/plans/001-credential-helper/tasks/` directory

---

## Change Footnotes Ledger

**NOTE**: This section will be populated during implementation by plan-6.

During implementation, footnote tags from task Notes will be added here with details per AGENTS.md:

[^1]: [To be added during implementation]  
[^2]: [To be added during implementation]  
...

---

**End of Plan**
