package gitstatus

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agrechin/gitree/internal/models"
	"github.com/agrechin/gitree/internal/testgit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	testgit.Isolate()
	os.Exit(m.Run())
}

// createTestRepoWithState creates a test repository on branch main in a specific Git state.
func createTestRepoWithState(t *testing.T, state string) string {
	t.Helper()

	if state == "bare" {
		return testgit.InitBare(t, t.TempDir())
	}

	repoPath := testgit.Init(t, t.TempDir())

	switch state {
	case "with-remote":
		testgit.Run(t, repoPath, "remote", "add", "origin", "https://github.com/test/repo.git")

	case "detached":
		testgit.Run(t, repoPath, "checkout", "--quiet", "--detach")

	case "with-changes":
		testgit.WriteFile(t, repoPath, "test.txt", "modified content")

	case "with-stash":
		testgit.WriteFile(t, repoPath, "test.txt", "stashed content")
		testgit.Run(t, repoPath, "stash", "--quiet")

	case "with-ahead":
		// Track origin/main at the first commit, then commit once more: 1 ahead, 0 behind.
		testgit.Run(t, repoPath, "remote", "add", "origin", "https://github.com/test/repo.git")
		testgit.Run(t, repoPath, "update-ref", "refs/remotes/origin/main", "HEAD")
		testgit.Run(t, repoPath, "branch", "--quiet", "--set-upstream-to=origin/main")
		testgit.WriteFile(t, repoPath, "test2.txt", "new file")
		testgit.Run(t, repoPath, "add", "test2.txt")
		testgit.Run(t, repoPath, "commit", "--quiet", "--message=Second commit")
	}

	return repoPath
}

func extractPath(t *testing.T, repoPath string) (*models.GitStatus, error) {
	t.Helper()

	return Extract(t.Context(), &models.Repository{Path: repoPath}, nil)
}

func TestExtract_GetsBranchName(t *testing.T) {
	status, err := extractPath(t, createTestRepoWithState(t, "basic"))

	require.NoError(t, err)
	assert.Equal(t, "main", status.Branch)
	assert.False(t, status.IsDetached)
}

func TestExtract_DetectsDetachedHEAD(t *testing.T) {
	status, err := extractPath(t, createTestRepoWithState(t, "detached"))

	require.NoError(t, err)
	assert.Equal(t, "DETACHED", status.Branch)
	assert.True(t, status.IsDetached)
}

func TestExtract_CalculatesAheadBehindCounts(t *testing.T) {
	status, err := extractPath(t, createTestRepoWithState(t, "with-ahead"))

	require.NoError(t, err)
	assert.Equal(t, 1, status.Ahead, "should be 1 commit ahead")
	assert.Equal(t, 0, status.Behind, "should be 0 commits behind")
	assert.True(t, status.HasRemote)
}

func TestExtract_DetectsNoRemote(t *testing.T) {
	status, err := extractPath(t, createTestRepoWithState(t, "basic"))

	require.NoError(t, err)
	assert.False(t, status.HasRemote)
	assert.Equal(t, 0, status.Ahead)
	assert.Equal(t, 0, status.Behind)
}

func TestExtract_RemoteWithoutUpstreamIsNotTracked(t *testing.T) {
	status, err := extractPath(t, createTestRepoWithState(t, "with-remote"))

	require.NoError(t, err)
	assert.False(t, status.HasRemote, "a remote alone does not give the branch an upstream")
	assert.Empty(t, status.Error)
}

func TestExtract_DetectsStashes(t *testing.T) {
	status, err := extractPath(t, createTestRepoWithState(t, "with-stash"))

	require.NoError(t, err)
	assert.True(t, status.HasStashes)
	assert.False(t, status.HasChanges, "stashing leaves a clean working tree")
}

func TestExtract_DetectsUncommittedChanges(t *testing.T) {
	status, err := extractPath(t, createTestRepoWithState(t, "with-changes"))

	require.NoError(t, err)
	assert.True(t, status.HasChanges)
}

// status.showUntrackedFiles only changes what `git status` prints; untracked work still needs attention.
func TestExtract_DetectsUntrackedFilesWhenHiddenByConfig(t *testing.T) {
	repoPath := createTestRepoWithState(t, "basic")
	testgit.Run(t, repoPath, "config", "status.showUntrackedFiles", "no")
	testgit.WriteFile(t, repoPath, "untracked.txt", "new work")

	status, err := extractPath(t, repoPath)

	require.NoError(t, err)
	assert.True(t, status.HasChanges)
}

// `git add -N` leaves an intent-to-add entry (XY ".A") as the only change.
func TestExtract_DetectsIntentToAddFiles(t *testing.T) {
	repoPath := createTestRepoWithState(t, "basic")
	testgit.WriteFile(t, repoPath, "planned.txt", "added later")
	testgit.Run(t, repoPath, "add", "--intent-to-add", "planned.txt")

	status, err := extractPath(t, repoPath)

	require.NoError(t, err)
	assert.True(t, status.HasChanges)
}

// Variables like GIT_DIR, set when gitree runs from a git hook, must not redirect git to the caller's repository.
func TestExtract_IgnoresInheritedRepositorySelectors(t *testing.T) {
	caller := createTestRepoWithState(t, "basic")
	scanned := createTestRepoWithState(t, "basic")
	testgit.Run(t, scanned, "switch", "--quiet", "--create", "feature")

	t.Setenv("GIT_DIR", filepath.Join(caller, ".git"))
	t.Setenv("GIT_WORK_TREE", caller)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(caller, ".git", "index"))

	status, err := extractPath(t, scanned)

	require.NoError(t, err)
	assert.Equal(t, "feature", status.Branch)
}

func TestExtract_HandlesBareRepositories(t *testing.T) {
	repoPath := createTestRepoWithState(t, "bare")

	status, err := Extract(t.Context(), &models.Repository{Path: repoPath, IsBare: true}, nil)

	require.NoError(t, err)
	assert.Equal(t, "main", status.Branch, "unborn HEAD still names its branch")
	assert.False(t, status.HasChanges, "bare repo should not have changes")
	assert.False(t, status.HasRemote)
}

func TestExtract_BareRepositoryWithUpstream(t *testing.T) {
	source := createTestRepoWithState(t, "with-ahead")
	repoPath := filepath.Join(t.TempDir(), "mirror.git")
	testgit.Run(t, filepath.Dir(repoPath), "clone", "--quiet", "--bare", source, repoPath)
	testgit.Run(t, repoPath, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	testgit.Run(t, repoPath, "update-ref", "refs/remotes/origin/main", "HEAD~1")
	testgit.Run(t, repoPath, "config", "branch.main.remote", "origin")
	testgit.Run(t, repoPath, "config", "branch.main.merge", "refs/heads/main")

	status, err := Extract(t.Context(), &models.Repository{Path: repoPath, IsBare: true}, nil)

	require.NoError(t, err)
	assert.Equal(t, "main", status.Branch)
	assert.True(t, status.HasRemote)
	assert.Equal(t, 1, status.Ahead)
	assert.Equal(t, 0, status.Behind)
}

func TestExtract_HandlesCorruptedRepos(t *testing.T) {
	tempDir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(tempDir, ".git"), 0o750))

	status, err := extractPath(t, tempDir)

	require.Error(t, err)
	assert.Equal(t, models.BranchUnavailable, status.Branch)
	assert.Contains(t, status.Error, "not a git repository")
}

// A broken repository nested in a healthy one must fail rather than report the enclosing repository.
func TestExtract_DoesNotFallBackToEnclosingRepository(t *testing.T) {
	outer := createTestRepoWithState(t, "basic")
	inner := filepath.Join(outer, "inner")
	require.NoError(t, os.MkdirAll(filepath.Join(inner, ".git"), 0o750))

	status, err := extractPath(t, inner)

	require.Error(t, err)
	assert.Equal(t, models.BranchUnavailable, status.Branch)
}

func TestExtract_RespectsContextTimeout(t *testing.T) {
	repoPath := createTestRepoWithState(t, "basic")

	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()

	status, err := Extract(ctx, &models.Repository{Path: repoPath}, nil)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, models.BranchUnavailable, status.Branch)
	assert.Equal(t, "timeout", status.Error)
}

func TestExtract_WithTimeoutOption(t *testing.T) {
	repoPath := createTestRepoWithState(t, "basic")

	status, err := Extract(t.Context(), &models.Repository{Path: repoPath}, &ExtractOptions{Timeout: 5 * time.Second})

	require.NoError(t, err)
	assert.Equal(t, "main", status.Branch)
}

func TestExtract_NonExistentPath(t *testing.T) {
	status, err := extractPath(t, "/nonexistent/path")

	require.Error(t, err)
	assert.Equal(t, models.BranchUnavailable, status.Branch)
	assert.NotEmpty(t, status.Error)
}

func TestExtractBatch_ConcurrentProcessing(t *testing.T) {
	repos := make(map[string]*models.Repository)
	for i := range 5 {
		repoPath := createTestRepoWithState(t, "basic")
		repos[repoPath] = &models.Repository{Path: repoPath, Name: fmt.Sprintf("repo%d", i)}
	}

	batchResult := ExtractBatch(t.Context(), repos, &ExtractOptions{Timeout: 10 * time.Second, MaxConcurrency: 3})

	assert.Len(t, batchResult.Statuses, 5)
	assert.Equal(t, 5, batchResult.SuccessCount)
	assert.Equal(t, 0, batchResult.FailureCount)
	assert.Empty(t, batchResult.FailedRepos)

	for path, status := range batchResult.Statuses {
		assert.Equal(t, "main", status.Branch, "repo %s", path)
	}
}

func TestExtractBatch_AggregateErrors(t *testing.T) {
	validRepoPath := createTestRepoWithState(t, "basic")
	invalidRepoPath := "/nonexistent/path/to/repo"

	repos := map[string]*models.Repository{
		validRepoPath:   {Path: validRepoPath, Name: "valid"},
		invalidRepoPath: {Path: invalidRepoPath, Name: "invalid"},
	}

	batchResult := ExtractBatch(t.Context(), repos, &ExtractOptions{Timeout: 10 * time.Second, MaxConcurrency: 2})

	assert.Len(t, batchResult.Statuses, 2, "both valid and invalid repos should be in Statuses map")
	assert.Equal(t, 1, batchResult.SuccessCount)
	assert.Equal(t, 1, batchResult.FailureCount)
	assert.Contains(t, batchResult.FailedRepos, invalidRepoPath)
	assert.NotEmpty(t, batchResult.Statuses[invalidRepoPath].Error)
}

func TestExtractBatch_EmptyRepos(t *testing.T) {
	batchResult := ExtractBatch(t.Context(), map[string]*models.Repository{}, nil)

	assert.Empty(t, batchResult.Statuses)
	assert.Equal(t, 0, batchResult.SuccessCount)
	assert.Equal(t, 0, batchResult.FailureCount)
}

func TestExtractBatch_RespectsContextCancellation(t *testing.T) {
	repos := make(map[string]*models.Repository)
	for i := range 10 {
		repoPath := createTestRepoWithState(t, "basic")
		repos[repoPath] = &models.Repository{Path: repoPath, Name: fmt.Sprintf("repo%d", i)}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	batchResult := ExtractBatch(ctx, repos, &ExtractOptions{MaxConcurrency: 2})

	assert.Empty(t, batchResult.Statuses, "no repository is processed after cancellation")
}
