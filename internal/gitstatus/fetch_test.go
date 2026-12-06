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

// createTestRepoWithLocalRemote creates a repository on main that tracks origin/main in a local bare remote.
func createTestRepoWithLocalRemote(t *testing.T) string {
	t.Helper()

	remotePath := testgit.InitBare(t, filepath.Join(t.TempDir(), "remote.git"))
	repoPath := testgit.Init(t, t.TempDir())
	testgit.Run(t, repoPath, "remote", "add", "origin", remotePath)
	testgit.Run(t, repoPath, "push", "--quiet", "--set-upstream", "origin", "main")

	return repoPath
}

// T_F001: Test fetchFromOrigin with valid origin remote.
func TestFetchFromOrigin_Success(t *testing.T) {
	repoPath := createTestRepoWithLocalRemote(t)

	ctx := context.Background()
	opts := &ExtractOptions{
		Timeout:      10 * time.Second,
		FetchRetries: 3,
	}

	result := fetchFromOrigin(ctx, repoPath, opts)

	assert.True(t, result.Success, "fetch should succeed or be already up-to-date")
	assert.False(t, result.Skipped)
	assert.NoError(t, result.Error)
}

// T_F002: Test fetchFromOrigin with no origin remote (should skip, not error).
func TestFetchFromOrigin_NoOrigin(t *testing.T) {
	// Create repo without origin
	repoPath := createTestRepoWithState(t, "basic")

	ctx := context.Background()
	opts := &ExtractOptions{
		Timeout:      10 * time.Second,
		FetchRetries: 3,
	}

	result := fetchFromOrigin(ctx, repoPath, opts)

	assert.True(t, result.Skipped)
	assert.False(t, result.Success)
	assert.NoError(t, result.Error)
}

// T_F003: Test fetchFromOrigin already up-to-date.
// Removed

// T_F004: Test calculateBackoff returns correct delays.
func TestCalculateBackoff(t *testing.T) {
	tests := []struct {
		attempt  int
		expected time.Duration
	}{
		{1, 500 * time.Millisecond},
		{2, 1 * time.Second},
		{3, 2 * time.Second},
		{4, 4 * time.Second},
		{5, 8 * time.Second},
		{6, 10 * time.Second}, // capped at max
		{10, 10 * time.Second},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("attempt_%d", tt.attempt), func(t *testing.T) {
			actual := calculateBackoff(tt.attempt)
			assert.Equal(t, tt.expected, actual)
		})
	}
}

// T_F005: Test context timeout is respected.
func TestFetchFromOrigin_RespectsTimeout(t *testing.T) {
	repoPath := createTestRepoWithLocalRemote(t)

	// Create context with very short timeout
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
	defer cancel()

	// Wait a moment to ensure timeout fires
	time.Sleep(10 * time.Millisecond)

	opts := &ExtractOptions{
		Timeout:      10 * time.Second,
		FetchRetries: 1,
	}

	result := fetchFromOrigin(ctx, repoPath, opts)

	// Should return context error
	require.Error(t, result.Error)
	assert.False(t, result.Success)
}

// T_F006: Test fetchBatch concurrent processing.
func TestFetchBatch_ConcurrentProcessing(t *testing.T) {
	// Create multiple test repos with local remotes
	repos := make(map[string]*models.Repository)
	for i := range 3 {
		repoPath := createTestRepoWithLocalRemote(t)
		repoName := fmt.Sprintf("repo%d", i)
		repos[repoPath] = &models.Repository{
			Path: repoPath,
			Name: repoName,
		}
	}

	ctx := context.Background()
	opts := &ExtractOptions{
		Timeout:        10 * time.Second,
		MaxConcurrency: 3,
		FetchRetries:   3,
	}
	batchResult := &models.BatchResult{
		Statuses: make(map[string]*models.GitStatus),
	}

	fetchBatch(ctx, repos, opts, batchResult)

	assert.NotNil(t, batchResult.FetchStats)
	assert.Equal(t, 3, batchResult.FetchStats.TotalAttempted)
	assert.Equal(t, 3, batchResult.FetchStats.Successful)
	assert.Equal(t, 0, batchResult.FetchStats.Failed)
}

// T_F007: Test fetchBatch skips bare repositories.
func TestFetchBatch_SkipsBareRepos(t *testing.T) {
	// Create a bare repo and a regular repo
	bareRepoPath := createTestRepoWithState(t, "bare")
	regularRepoPath := createTestRepoWithLocalRemote(t)

	repos := map[string]*models.Repository{
		bareRepoPath:    {Path: bareRepoPath, Name: "bare", IsBare: true},
		regularRepoPath: {Path: regularRepoPath, Name: "regular", IsBare: false},
	}

	ctx := context.Background()
	opts := &ExtractOptions{
		Timeout:        10 * time.Second,
		MaxConcurrency: 2,
		FetchRetries:   3,
	}
	batchResult := &models.BatchResult{
		Statuses: make(map[string]*models.GitStatus),
	}

	fetchBatch(ctx, repos, opts, batchResult)

	assert.NotNil(t, batchResult.FetchStats)
	// Bare repo should be skipped, regular should be attempted
	assert.Equal(t, 1, batchResult.FetchStats.TotalAttempted)
	assert.Equal(t, 1, batchResult.FetchStats.Skipped) // bare repo
	assert.Equal(t, 1, batchResult.FetchStats.Successful)
}

// T_F008: Test fetchBatch with no origin remote skips gracefully.
func TestFetchBatch_NoOriginSkipped(t *testing.T) {
	// Create repo without origin
	repoPath := createTestRepoWithState(t, "basic")

	repos := map[string]*models.Repository{
		repoPath: {Path: repoPath, Name: "no-origin"},
	}

	ctx := context.Background()
	opts := &ExtractOptions{
		Timeout:        10 * time.Second,
		MaxConcurrency: 2,
		FetchRetries:   3,
	}
	batchResult := &models.BatchResult{
		Statuses: make(map[string]*models.GitStatus),
	}

	fetchBatch(ctx, repos, opts, batchResult)

	assert.NotNil(t, batchResult.FetchStats)
	// Should be counted as attempted then decremented when skipped
	assert.Equal(t, 0, batchResult.FetchStats.TotalAttempted)
	assert.Equal(t, 1, batchResult.FetchStats.Skipped)
	assert.Equal(t, 0, batchResult.FetchStats.Failed)
}

// Fetch picks up commits pushed by others, so ahead/behind reflects the remote.
func TestExtractBatch_FetchUpdatesBehindCount(t *testing.T) {
	repoPath := createTestRepoWithLocalRemote(t)
	remotePath := testgit.Run(t, repoPath, "remote", "get-url", "origin")

	other := filepath.Join(t.TempDir(), "other")
	testgit.Run(t, filepath.Dir(other), "clone", "--quiet", remotePath, other)
	testgit.WriteFile(t, other, "other.txt", "from another clone")
	testgit.Run(t, other, "add", "other.txt")
	testgit.Run(t, other, "commit", "--quiet", "--message=Remote commit")
	testgit.Run(t, other, "push", "--quiet")

	repos := map[string]*models.Repository{repoPath: {Path: repoPath, Name: "repo"}}
	opts := &ExtractOptions{Timeout: 10 * time.Second, MaxConcurrency: 1, Fetch: true, FetchRetries: 1}

	batchResult := ExtractBatch(t.Context(), repos, opts)

	assert.Equal(t, 1, batchResult.FetchStats.Successful)
	status := batchResult.Statuses[repoPath]
	assert.True(t, status.HasRemote)
	assert.Equal(t, 1, status.Behind)
	assert.Equal(t, 0, status.Ahead)
}

// An unreachable origin is reported as a fetch failure with git's reason.
func TestFetchFromOrigin_UnreachableRemote(t *testing.T) {
	repoPath := createTestRepoWithState(t, "basic")
	testgit.Run(t, repoPath, "remote", "add", "origin", filepath.Join(t.TempDir(), "missing.git"))

	result := fetchFromOrigin(t.Context(), repoPath, &ExtractOptions{Timeout: 10 * time.Second, FetchRetries: 1})

	assert.False(t, result.Success)
	assert.False(t, result.Skipped)
	require.Error(t, result.Error)
	assert.Contains(t, result.Error.Error(), "git fetch: fatal:")
}

// A stalled helper process spawned by git (here upload-pack, in practice ssh or a credential helper)
// inherits git's stderr; the timeout must still end the fetch promptly.
func TestFetchFromOrigin_TimeoutKillsStalledHelpers(t *testing.T) {
	repoPath := createTestRepoWithLocalRemote(t)
	stall := filepath.Join(t.TempDir(), "stall.sh")
	require.NoError(t, os.WriteFile(stall, []byte("#!/bin/sh\nsleep 30\n"), 0o700))
	testgit.Run(t, repoPath, "config", "remote.origin.uploadpack", stall)

	start := time.Now()
	result := fetchFromOrigin(t.Context(), repoPath, &ExtractOptions{Timeout: 200 * time.Millisecond, FetchRetries: 1})

	require.ErrorIs(t, result.Error, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second, "fetch must not wait for the stalled helper")
}

// T_F009: Test fetchFromOrigin with non-existent path.
func TestFetchFromOrigin_NonExistentPath(t *testing.T) {
	ctx := context.Background()
	opts := &ExtractOptions{
		Timeout:      10 * time.Second,
		FetchRetries: 1,
	}

	result := fetchFromOrigin(ctx, "/nonexistent/path", opts)

	assert.False(t, result.Success)
	assert.False(t, result.Skipped)
	assert.Error(t, result.Error)
}

// T_F010: Test ExtractBatch with fetch enabled integrates properly.
func TestExtractBatch_WithFetchEnabled(t *testing.T) {
	// Create repo with local remote
	repoPath := createTestRepoWithLocalRemote(t)

	repos := map[string]*models.Repository{
		repoPath: {Path: repoPath, Name: "test-repo"},
	}

	ctx := context.Background()
	opts := &ExtractOptions{
		Timeout:        10 * time.Second,
		MaxConcurrency: 2,
		Fetch:          true,
		FetchRetries:   3,
	}

	batchResult := ExtractBatch(ctx, repos, opts)

	// Should have both status and fetch stats
	assert.Len(t, batchResult.Statuses, 1)
	assert.NotNil(t, batchResult.FetchStats)
	assert.Equal(t, 1, batchResult.FetchStats.TotalAttempted)
}

// T_F011: Test ExtractBatch with fetch disabled.
func TestExtractBatch_WithFetchDisabled(t *testing.T) {
	repoPath := createTestRepoWithState(t, "basic")

	repos := map[string]*models.Repository{
		repoPath: {Path: repoPath, Name: "test-repo"},
	}

	ctx := context.Background()
	opts := &ExtractOptions{
		Timeout:        10 * time.Second,
		MaxConcurrency: 2,
		Fetch:          false,
	}

	batchResult := ExtractBatch(ctx, repos, opts)

	// Should have status but no fetch stats
	assert.Len(t, batchResult.Statuses, 1)
	assert.Nil(t, batchResult.FetchStats)
}

// T_F012: Test DefaultOptions sets correct fetch defaults.
func TestDefaultOptions_FetchDefaults(t *testing.T) {
	opts := DefaultOptions()

	assert.True(t, opts.Fetch, "Fetch should be enabled by default")
	assert.Equal(t, defaultFetchRetries, opts.FetchRetries, "FetchRetries should match default")
}
