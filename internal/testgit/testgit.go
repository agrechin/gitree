// Package testgit builds Git repositories for tests with the git CLI, isolated from the user's git configuration.
package testgit

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	userName  = "Test User"
	userEmail = "test@example.com"
	dirPerm   = 0o750
	filePerm  = 0o600
)

// isolatedEnv makes git ignore system and global configuration (signing, hooks, excludes, aliases)
// and fixes the identity used for commits.
//
//nolint:gochecknoglobals // Immutable environment table.
var isolatedEnv = map[string]string{
	"GIT_CONFIG_GLOBAL":   os.DevNull,
	"GIT_CONFIG_NOSYSTEM": "1",
	"GIT_AUTHOR_NAME":     userName,
	"GIT_AUTHOR_EMAIL":    userEmail,
	"GIT_COMMITTER_NAME":  userName,
	"GIT_COMMITTER_EMAIL": userEmail,
}

// Isolate applies the isolated git environment to the current process and its children.
// Call it from TestMain so that both fixtures and the code under test see the same configuration.
func Isolate() {
	for key, value := range isolatedEnv {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}
}

// Run runs git in dir and returns trimmed stdout, failing the test on error.
func Run(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // G204: fixed executable, arguments come from tests
	cmd.Dir = dir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Run(), "git %v: %s", args, stderr.String())

	return string(bytes.TrimSpace(stdout.Bytes()))
}

// Init creates a repository on branch main at dir with one committed file.
func Init(t *testing.T, dir string) string {
	t.Helper()

	Run(t, filepath.Dir(dir), "init", "--quiet", "--initial-branch=main", dir)
	WriteFile(t, dir, "test.txt", "initial content")
	Run(t, dir, "add", "test.txt")
	Run(t, dir, "commit", "--quiet", "--message=Initial commit")

	return dir
}

// InitBare creates a bare repository on branch main at dir.
func InitBare(t *testing.T, dir string) string {
	t.Helper()

	Run(t, filepath.Dir(dir), "init", "--quiet", "--bare", "--initial-branch=main", dir)

	return dir
}

// WriteFile writes content to a file relative to dir, creating parent directories.
func WriteFile(t *testing.T, dir, name, content string) {
	t.Helper()

	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), dirPerm))
	require.NoError(t, os.WriteFile(path, []byte(content), filePerm))
}
