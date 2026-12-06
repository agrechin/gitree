package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unsupportedExtensionErr is what go-git reports for a v0 repository that enables extensions.worktreeConfig,
// a layout the git CLI accepts but go-git refuses to open.
const unsupportedExtensionErr = "core.repositoryformatversion does not support extension: worktreeconfig"

// buildGitree compiles the CLI into a temp dir and returns the binary path.
func buildGitree(t *testing.T) string {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "gitree")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "go build failed: %s", out)

	return bin
}

// createUnopenableRepo creates a repository that go-git cannot open: format version 0 with an extension enabled.
func createUnopenableRepo(t *testing.T, parent string) string {
	t.Helper()

	repoPath := filepath.Join(parent, "broken")
	_, err := git.PlainInit(repoPath, false)
	require.NoError(t, err)

	configPath := filepath.Join(repoPath, ".git", "config")
	f, err := os.OpenFile(configPath, os.O_APPEND|os.O_WRONLY, 0o644)
	require.NoError(t, err)
	_, err = f.WriteString("[extensions]\n\tworktreeConfig = true\n")
	require.NoError(t, err)
	require.NoError(t, f.Close())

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
			expected: []string{"Fetch failures:\n  - " + repoPath + ": failed to open repository: " + unsupportedExtensionErr},
		},
		{
			name: "debug logs fetch and status errors",
			args: []string{root, "--no-color", "--debug"},
			expected: []string{
				"DEBUG: Fetch failed for " + repoPath + ": failed to open repository: " + unsupportedExtensionErr,
				"DEBUG: Status extraction failed for " + repoPath + ": failed to open repository: " + unsupportedExtensionErr,
			},
		},
		{
			name:     "debug logs status error without fetch",
			args:     []string{root, "--no-color", "--debug", "--no-fetch"},
			expected: []string{"DEBUG: Status extraction failed for " + repoPath + ": failed to open repository: " + unsupportedExtensionErr},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			cmd := exec.CommandContext(t.Context(), bin, tt.args...)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			require.NoError(t, cmd.Run(), "stderr: %s", stderr.String())

			assert.Contains(t, stdout.String(), "broken [[ N/A | error ]]")
			for _, want := range tt.expected {
				assert.Contains(t, stderr.String(), want)
			}
		})
	}
}
