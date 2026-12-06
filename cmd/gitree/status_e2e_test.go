package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agrechin/gitree/internal/testgit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	testgit.Isolate()
	os.Exit(m.Run())
}

// createLoosePackedRepo stores every object in a loose-*.pack, the layout `git maintenance` leaves behind.
func createLoosePackedRepo(t *testing.T, path string) {
	t.Helper()

	testgit.Init(t, path)
	testgit.Run(t, path, "maintenance", "run", "--task=loose-objects")
	testgit.Run(t, path, "prune-packed")

	packs, err := filepath.Glob(filepath.Join(path, ".git", "objects", "pack", "loose-*.pack"))
	require.NoError(t, err)
	require.NotEmpty(t, packs, "fixture must pack objects into loose-*.pack")
	require.Regexp(t, `^0 objects,`, testgit.Run(t, path, "count-objects"), "no loose objects may remain")
}

// createDecomposedNameRepo commits a file whose name is NFD on disk; with core.precomposeunicode
// (the macOS default) git stores it NFC in the index.
func createDecomposedNameRepo(t *testing.T, path string) {
	t.Helper()

	testgit.Init(t, path)
	testgit.Run(t, path, "config", "core.precomposeunicode", "true")
	testgit.WriteFile(t, path, "й.txt", "й in NFD") // и + combining breve
	testgit.Run(t, path, "add", ".")
	testgit.Run(t, path, "commit", "--quiet", "--message=nfd name")
}

// createOrphanGitlinkRepo commits a gitlink (mode 160000) without .gitmodules over a plain directory,
// which git treats as an unpopulated submodule.
func createOrphanGitlinkRepo(t *testing.T, path string) {
	t.Helper()

	testgit.Init(t, path)
	testgit.WriteFile(t, path, "vendored/file.txt", "content of an embedded checkout")
	head := testgit.Run(t, path, "rev-parse", "HEAD")
	testgit.Run(t, path, "update-index", "--add", "--cacheinfo", "160000,"+head+",vendored")
	testgit.Run(t, path, "commit", "--quiet", "--message=gitlink")
}

// TestE2E_CleanRepositoriesMatchGitStatus covers layouts where `git status` is clean
// but a reimplementation of git can disagree; gitree must not mark them as changed.
func TestE2E_CleanRepositoriesMatchGitStatus(t *testing.T) {
	bin := buildGitree(t)
	root := t.TempDir()

	fixtures := map[string]func(*testing.T, string){
		"loose-packed": createLoosePackedRepo,
		"nfd-name":     createDecomposedNameRepo,
		"gitlink":      createOrphanGitlinkRepo,
	}
	for name, create := range fixtures {
		path := filepath.Join(root, name)
		create(t, path)
		require.Empty(t, testgit.Run(t, path, "status", "--porcelain"), "%s: fixture must be clean for git", name)
	}

	stdout, _ := execGitree(t, bin, root, "--all", "--no-fetch", "--no-color")

	for name := range fixtures {
		assert.Contains(t, stdout, name+" [[ main | ○ ]]\n", "%s must be reported clean", name)
	}
}

// TestE2E_ReportsRepositoryState drives the CLI over repositories in each state gitree flags.
func TestE2E_ReportsRepositoryState(t *testing.T) {
	bin := buildGitree(t)
	root := t.TempDir()

	remote := testgit.InitBare(t, filepath.Join(root, "remote.git"))

	synced := testgit.Init(t, filepath.Join(root, "synced"))
	testgit.Run(t, synced, "remote", "add", "origin", remote)
	testgit.Run(t, synced, "push", "--quiet", "--set-upstream", "origin", "main")

	diverged := filepath.Join(root, "diverged")
	testgit.Run(t, root, "clone", "--quiet", remote, diverged)
	testgit.WriteFile(t, synced, "upstream.txt", "pushed later")
	testgit.Run(t, synced, "add", "upstream.txt")
	testgit.Run(t, synced, "commit", "--quiet", "--message=upstream")
	testgit.Run(t, synced, "push", "--quiet")
	testgit.WriteFile(t, diverged, "local.txt", "local")
	testgit.Run(t, diverged, "add", "local.txt")
	testgit.Run(t, diverged, "commit", "--quiet", "--message=local")
	testgit.WriteFile(t, diverged, "stash.txt", "stash me")
	testgit.Run(t, diverged, "stash", "push", "--quiet", "--include-untracked")
	testgit.WriteFile(t, diverged, "test.txt", "dirty")

	stdout, stderr := execGitree(t, bin, root, "--no-color")

	assert.NotContains(t, stdout, "synced", "a clean repository in sync is hidden by default")
	assert.Contains(t, stdout, "diverged [[ main | ↑1 ↓1 $ * ]]", "fetch must reveal the upstream commit")
	assert.Contains(t, stdout, "remote.git [[ main | ○ ]]")
	assert.NotContains(t, stderr, "Fetch failures")
}
