# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

`gitree` is a CLI tool that recursively scans directories for Git repositories and displays them in a tree structure with status information. It runs the git CLI for Git operations (git must be in PATH) and implements concurrent status extraction with configurable timeouts.

**Default Behavior**: By default, gitree only shows repositories needing attention (uncommitted changes, non-main/master branches, ahead/behind remote, stashes, or no remote tracking). Use `--all` flag to show all repositories including clean ones.

**Usage**: `gitree [directory] [flags]`

The optional `directory` argument specifies which directory to scan (defaults to current directory).

**Available Flags**:

- `--version, -v`: Display version, commit hash, and build time
- `--no-color`: Disable color output (also respects NO_COLOR environment variable)
- `--all, -a`: Show all repositories including clean ones (default shows only repos needing attention)
- `--max-concurrent, -c`: Maximum concurrent git operations (default 50)
- `--debug`: Enable debug output
- `--no-fetch`: Skip fetching from remote (use local refs only)
- `--help, -h`: Display help information

## Build & Development Commands

All tasks are defined in `Taskfile.yaml` ([Task](https://taskfile.dev)); run `task --list` to see them.
Go commands run with `GOTOOLCHAIN` pinned to the `go` directive in `go.mod`. Build outputs go to `.build/`.

### Everyday

```bash
task                    # Development cycle: format + lint + test + build
task check              # Full CI / pre-push gate: lint, test, test:race, security, build
task hooks:install      # Point git at .githooks (pre-push runs `task check`)
```

### Building

```bash
task build              # Build binary to .build/bin/gitree
task run -- --all ~/src # Build and run with arguments
task clean              # Remove .build/
```

### Testing

```bash
task test               # Run unit tests
task test:race          # Run tests with race detector
task test:fuzz          # Run fuzz tests (FUZZ_TIME=15s per target; override with `task test:fuzz FUZZ_TIME=1m`)
task test:cover         # Coverage report in .build/coverage/
go test -run TestName ./internal/reposcan  # Run specific test
```

### Code Quality

```bash
task format             # golangci-lint auto-fixes + formatters (gci, gofmt, gofumpt, goimports)
task lint               # golangci-lint (default: all, includes govet and staticcheck)
task security           # gosec + govulncheck for every release target
```

### Release

Releases are published by CI (`.github/workflows/release.yml`) on a `v*` tag pushed from `main`.
The darwin binaries are signed with a Developer ID certificate and notarized by GoReleaser (quill);
the workflow fails if any `MACOS_*` signing secret is missing. The signing secrets and `TAP_GITHUB_TOKEN` live in the
`release` environment, which only `v*` tags can deploy to and which waits for the owner's approval.

```bash
task release:check      # Validate .goreleaser.yaml
task release:snapshot   # Local snapshot in .build/dist/ (signs/notarizes if MACOS_* are set in .env, see .env.example)
```

## Architecture

### Core Flow

1. **Scanner** (`internal/scanner/`) - Recursively walks directory tree, detects Git repositories (both regular and bare)
2. **Git Status** (`internal/gitstatus/`) - Concurrently extracts status for multiple repos with timeout controls
3. **Tree Formatter** (`internal/tree/`) - Builds hierarchical tree structure and formats ASCII output
4. **Main CLI** (`cmd/gitree/`) - Orchestrates scanner → status extraction → tree formatting pipeline

### Key Packages

**internal/scanner**

- `Scan()` - Main entry point for recursive directory scanning
- `IsGitRepository()` - Detects regular (.git dir) and bare repos (HEAD, refs/, objects/)
- Implements symlink loop detection via inode tracking
- Skips into repository contents once detected (FR-018)

**internal/gitstatus**

- `Extract()` - Single repo status extraction with timeout
- `ExtractBatch()` - Concurrent batch processing with semaphore-based concurrency control
- Extracts: branch, detached HEAD, upstream tracking, ahead/behind counts, stashes, uncommitted changes
- Runs the git CLI, not a Go reimplementation: one `git status --porcelain=v2 --branch --show-stash -z` per
  non-bare repo (parsed in `porcelain.go`); bare repos use `symbolic-ref` and `rev-list --count HEAD...HEAD@{upstream}`
- `runGit()` (`git.go`) confines discovery to the repo (`GIT_CEILING_DIRECTORIES`), skips optional locks
  (`GIT_OPTIONAL_LOCKS=0`), and runs git in its own session with prompts disabled so ssh/https cannot prompt
- Fetch runs `git fetch --no-auto-maintenance origin`, so git's own credential helpers and SSH config apply

**internal/tree**

- `Build()` - Constructs hierarchical tree from flat repository list
- `Format()` - Generates ASCII tree with box-drawing characters
- Handles intermediate directory nodes for nested repos

**internal/models**

- Core data structures: `Repository`, `GitStatus`, `TreeNode`, `ScanResult`
- Validation methods on all models
- `GitStatus.Format()` returns display string like `[[ main | ↑2 ↓1 $ * ]]`

### Concurrency Model

- Main program uses context with 5-minute timeout
- Git status extraction uses worker pool pattern with semaphore (default: 50 concurrent, configurable via `--max-concurrent`)
- Each repository status extraction has individual timeout (default: 10s)
- All operations respect context cancellation

### Error Handling

- Scanner: permission errors are non-fatal, collected in `ScanResult.Errors`
- Git status: partial status returned on errors (e.g., branch="unknown", Error field set)
- Validation errors use sentinel errors (`errScanResultValidation`, `errRepositoryValidation`, etc.)

## Testing Strategy

- All packages have `_test.go` files using testify/assert
- Scanner tests: use temp directories with actual Git repos
- Git status tests: create test repos with various states via `internal/testgit`, whose `Isolate()` (called from
  `TestMain`) hides the developer's global git config (e.g. commit signing) from fixtures and code under test
- Formatter tests: verify tree structure and ASCII output
- Fuzz tests: `*_fuzz_test.go` files test functions with random inputs to find panics
- Use `t.TempDir()` for test isolation
- File permissions in tests use octal notation (0o755, 0o644)

## Code Conventions

- Go 1.27+
- Uses golangci-lint with extensive linters enabled
- Line length limit: 140 characters
- Error wrapping: use `fmt.Errorf("message: %w", err)` with sentinel errors
- Constants: defined at package level with descriptive names (e.g., `defaultTimeout`, `defaultMaxConcurrent`)
- Structured logging: currently prints to stderr/stdout directly (spinner to stderr, output to stdout)

## Dependencies

- `git` CLI at runtime (checked at startup by `gitstatus.CheckGitAvailable()`)
- `github.com/briandowns/spinner` - Terminal spinner for progress indication
- `github.com/stretchr/testify` - Testing assertions and mocking

## Key Implementation Details

- **Bare repository detection**: Checks for HEAD file + refs/ and objects/ directories in repo root
- **Symlink handling**: Uses inode tracking to prevent loops, marks repos reached via symlinks
- **Status display**: Symbols in git status: ○ (no upstream tracked), ↑ (ahead), ↓ (behind), $ (stashes), * (uncommitted)
- **Tree building**: Converts flat repository list into hierarchy, creates intermediate directory nodes as needed
- **Performance**: Spinner updates during long operations, concurrent git status extraction for speed

## Active Technologies

- Go 1.27+
- cobra (github.com/spf13/cobra) – CLI framework
- git CLI – status, fetch and credentials (`git status --porcelain=v2`)
- fatih/color (github.com/fatih/color) – Terminal color output
- briandowns/spinner (github.com/briandowns/spinner) – Terminal spinner for progress indication

## Recent Changes

- Replaced go-git with the git CLI: go-git disagreed with git on `loose-*.pack` packs, `core.precomposeunicode`
  and gitlinks without `.gitmodules`, producing false `*` and errors

- 004-debug-logging: Added debug logging support with --debug flag
- 003-cobra-cli-flags: Added filtering flags to CLI using cobra
- 002-colorized-status-output: Enhanced status output with color coding
