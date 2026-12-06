# gitree

[![Build](https://github.com/agrechin/gitree/actions/workflows/build.yml/badge.svg)](https://github.com/agrechin/gitree/actions/workflows/build.yml)
[![Release](https://github.com/agrechin/gitree/actions/workflows/release.yml/badge.svg)](https://github.com/agrechin/gitree/actions/workflows/release.yml)
[![Gitleaks](https://github.com/agrechin/gitree/actions/workflows/gitleaks.yml/badge.svg)](https://github.com/agrechin/gitree/actions/workflows/gitleaks.yml)

[![Go Report Card](https://goreportcard.com/badge/github.com/agrechin/gitree)](https://goreportcard.com/report/github.com/agrechin/gitree)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/agrechin/gitree/badge)](https://scorecard.dev/viewer/?uri=github.com/agrechin/gitree)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](https://opensource.org/licenses/MIT)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/11496/badge)](https://www.bestpractices.dev/projects/11496)
[![FOSSA Status](https://app.fossa.com/api/projects/git%2Bgithub.com%2Fagrechin%2Fgitree.svg?type=shield)](https://app.fossa.com/projects/git%2Bgithub.com%2Fagrechin%2Fgitree?ref=badge_shield)

**gitree** is a CLI tool that recursively scans directories for Git repositories and displays them in a tree structure with inline status information.

## About

This project serves as an exploration of [spec-kit](https://github.com/github/spec-kit), a specification-driven development framework. All design artifacts,
implementation plans, and project governance are maintained in the `.specify/` directory.

## Features

- **Tree visualization**: Displays Git repositories in an ASCII tree structure (similar to the `tree` command)
- **Inline Git status**: Shows branch name, ahead/behind counts, stashes, and uncommitted changes
- **Concurrent scanning**: Asynchronously extracts Git status for multiple repositories in parallel
- **Bare repository support**: Detects and displays both regular and bare repositories
- **Graceful error handling**: Continues operation when encountering inaccessible repositories

Example output:

```text
.
├── project-a [[ main | ↑2 ↓1 $ * ]]
├── project-b [[ develop | ○ ]]
└── libs
    ├── lib-core [[ main ]]
    └── lib-utils [[ DETACHED | * ]]
```

**Status symbols**:

- Branch name or `DETACHED` for detached HEAD
- `↑N` - commits ahead of remote
- `↓N` - commits behind remote
- `○` - no remote configured
- `$` - has stashes
- `*` - has uncommitted changes
- `bare` - bare repository

## Installation

> [!IMPORTANT]
> Windows is not currently supported. This tool is designed exclusively for Linux and macOS.
> `git` must be installed and in your `PATH`: gitree reads status through it, so results always match `git status`.

### Homebrew (macOS)

The easiest way to install on macOS is using Homebrew:

```bash
brew tap agrechin/tap
brew install --cask gitree
```

<details>
<summary>Upgrade/Uninstall</summary>

**Upgrade:**

```bash
brew upgrade --cask gitree
```

**Uninstall:**

```bash
brew uninstall --cask gitree
```

</details>

### Pre-built Binaries

Download the latest release binaries from the [releases page](https://github.com/agrechin/gitree/releases) and follow the best practices for your OS to install them.

### Using Go Install

If you have Go 1.27+ installed:

```bash
go install github.com/agrechin/gitree/cmd/gitree@latest
```

Installs to `$GOPATH/bin/gitree` (typically `$HOME/go/bin/gitree`). Ensure `$GOPATH/bin` is in your PATH:

```bash
export PATH="$PATH:$(go env GOPATH)/bin"
```

<details>
<summary>Install a specific version</summary>

Use a [release tag](https://github.com/agrechin/gitree/releases) instead of `@latest`:

```bash
go install github.com/agrechin/gitree/cmd/gitree@vX.Y.Z
```

Releases up to v0.9.1 were published under the previous module path and install only as
`github.com/andreygrechin/gitree/cmd/gitree@v0.9.1`.

</details>

<details>
<summary>Upgrade/Uninstall</summary>

**Upgrade:** Run the same command with `@latest` or a newer version tag.

**Uninstall:**

```bash
rm $(go env GOPATH)/bin/gitree
```

</details>

### From Source

```bash
git clone https://github.com/agrechin/gitree.git
cd gitree
task build
.build/bin/gitree
```

## Build

Development tasks use [Task](https://taskfile.dev) (`brew install go-task`). Run `task --list` to see them all.

```bash
task build              # Build binary to .build/bin/gitree
```

## Usage

Run from any directory to scan for Git repositories:

```shell
$ .build/bin/gitree -h
gitree scans the current directory and its subdirectories for Git repositories,
displays them in a tree structure with status information.

By default, only repositories needing attention are shown (uncommitted changes,
non-main/master branches, ahead/behind remote, stashes, or no remote tracking).
Use --all to show all repositories including clean ones.

Usage:
  gitree [flags]

Flags:
  -a, --all        Show all repositories including clean ones (default shows only repos needing attention)
  -h, --help       help for gitree
      --no-color   Disable color output
  -v, --version    Display version information
```

The tool will recursively scan the current directory and display all Git repositories in a tree format with their status.

## Development

See [CLAUDE.md](CLAUDE.md) for build commands, architecture details, and development conventions.

### Testing

```bash
task                    # Format, lint, test, and build (development cycle)
task test               # Run unit tests
task lint               # Run golangci-lint
task check              # Full CI gate: lint, unit + race tests, security, build
task hooks:install      # Run `task check` before every git push
```

### Project Governance

This project follows a constitution-driven development approach. See `.specify/memory/constitution.md` for core principles including:

- **Library-First**: Features start as standalone libraries
- **CLI Interface**: Text in/out protocol with JSON and human-readable formats
- **Test-First**: Mandatory TDD with Red-Green-Refactor cycle
- **Observability**: Structured logging and debuggability
- **Simplicity**: YAGNI principles with complexity tracking

## License

MIT
