package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/agrechin/gitree/internal/testgit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// notARepositoryErr is what git reports for a .git directory whose HEAD is unreadable.
const notARepositoryErr = "fatal: not a git repository (or any of the parent directories): .git"

// buildGitree compiles the CLI into a temp dir and returns the binary path.
func buildGitree(t *testing.T) string {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "gitree")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "go build failed: %s", out)

	return bin
}

// execGitree runs the CLI binary and returns stdout and stderr, failing the test on a non-zero exit.
func execGitree(t *testing.T, bin string, args ...string) (stdout, stderr string) {
	t.Helper()

	var outBuf, errBuf bytes.Buffer
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	require.NoError(t, cmd.Run(), "stderr: %s", errBuf.String())

	return outBuf.String(), errBuf.String()
}

// createUnopenableRepo creates a directory the scanner detects as a repository but git cannot open.
func createUnopenableRepo(t *testing.T, parent string) string {
	t.Helper()

	repoPath := testgit.Init(t, filepath.Join(parent, "broken"))
	require.NoError(t, os.WriteFile(filepath.Join(repoPath, ".git", "HEAD"), []byte("garbage\n"), 0o600))

	return repoPath
}

// TestE2E_ReportsReasonForFailedRepository verifies the user sees why a repository failed,
// both in the fetch failure summary and, with --debug, for status extraction.
func TestE2E_ReportsReasonForFailedRepository(t *testing.T) {
	bin := buildGitree(t)
	root := t.TempDir()
	repoPath := createUnopenableRepo(t, root)

	tests := []struct {
		name     string
		args     []string
		expected []string
	}{
		{
			name:     "fetch failure summary includes the error",
			args:     []string{root, "--no-color"},
			expected: []string{"Fetch failures:\n  - " + repoPath + ": git remote: " + notARepositoryErr},
		},
		{
			name: "debug logs fetch and status errors",
			args: []string{root, "--no-color", "--debug"},
			expected: []string{
				"DEBUG: Fetch failed for " + repoPath + ": git remote: " + notARepositoryErr,
				"DEBUG: Status extraction failed for " + repoPath + ": git status: " + notARepositoryErr,
			},
		},
		{
			name:     "debug logs status error without fetch",
			args:     []string{root, "--no-color", "--debug", "--no-fetch"},
			expected: []string{"DEBUG: Status extraction failed for " + repoPath + ": git status: " + notARepositoryErr},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr := execGitree(t, bin, tt.args...)

			assert.Contains(t, stdout, "broken [[ N/A | error ]]")
			for _, want := range tt.expected {
				assert.Contains(t, stderr, want)
			}
		})
	}
}
