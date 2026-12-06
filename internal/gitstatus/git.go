package gitstatus

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// exitCodeUnknown is returned by exitCode when the error does not carry a process exit status.
	exitCodeUnknown = -1
	// pipeDrainTimeout bounds the wait for output pipes after git is killed or exits.
	pipeDrainTimeout = time.Second
)

// gitError reports a failed git invocation with the most relevant line of its stderr.
type gitError struct {
	command string // git subcommand, e.g. "status"
	stderr  string // first fatal/error line of stderr, or its first line
	err     error  // underlying *exec.ExitError or start error
}

func (e *gitError) Error() string {
	if e.stderr != "" {
		return "git " + e.command + ": " + e.stderr
	}

	return "git " + e.command + ": " + e.err.Error()
}

func (e *gitError) Unwrap() error {
	return e.err
}

// runGit runs git with args inside repoPath and returns its stdout.
//
// The environment drops inherited repository selectors such as GIT_DIR, confines repository discovery to
// repoPath itself (a broken repository never resolves to an enclosing one), disables optional index locks so
// scanning never blocks the user's own git commands, and disables credential prompts. The child also runs in its
// own session, so ssh cannot prompt on the terminal, and cancellation kills every process git started.
func runGit(ctx context.Context, repoPath string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // G204: fixed executable, arguments are built by gitree
	cmd.Dir = repoPath
	cmd.Env = gitEnv(repoPath)
	cmd.WaitDelay = pipeDrainTimeout
	detach(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, &gitError{command: args[0], err: ctxErr}
		}

		return nil, &gitError{command: args[0], stderr: relevantLine(stderr.String()), err: err}
	}

	return stdout.Bytes(), nil
}

// gitEnv returns the inherited environment without repository selectors, plus gitree's isolation settings.
func gitEnv(repoPath string) []string {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")

		return isRepoSelector(name)
	})

	return append(env,
		"GIT_CEILING_DIRECTORIES="+filepath.Dir(repoPath),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
	)
}

// isRepoSelector reports whether a variable points git at a specific repository, work tree, index or object
// store. gitree inherits these when run from a git hook, and they override cmd.Dir. The list is
// `git rev-parse --local-env-vars`, the variables git clears itself when it switches repositories, minus
// GIT_CONFIG_PARAMETERS and GIT_CONFIG_COUNT, which carry configuration (`git -c`) rather than a location.
func isRepoSelector(name string) bool {
	switch name {
	case "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE",
		"GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE", "GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS",
		"GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_SHALLOW_FILE", "GIT_COMMON_DIR":
		return true
	default:
		return false
	}
}

// relevantLine picks the line of git's stderr that explains a failure.
func relevantLine(stderr string) string {
	var first string
	for line := range strings.Lines(stderr) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "fatal:") || strings.HasPrefix(line, "error:") {
			return line
		}
		if first == "" {
			first = line
		}
	}

	return first
}

// exitCode returns the exit status of a failed git process, or exitCodeUnknown.
func exitCode(err error) int {
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode()
	}

	return exitCodeUnknown
}

// CheckGitAvailable reports whether the git executable can be found in PATH.
func CheckGitAvailable() error {
	if _, err := exec.LookPath("git"); err != nil {
		return fmt.Errorf("gitree requires git in PATH: %w", err)
	}

	return nil
}
