// Package gitstatus extracts repository status by running the git CLI.
package gitstatus

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/agrechin/gitree/internal/models"
)

// ExtractOptions configures the Git status extraction behavior.
type ExtractOptions struct {
	// Timeout is the maximum time to spend extracting status for a single repository
	Timeout time.Duration

	// MaxConcurrency limits the number of repositories processed concurrently in ExtractBatch
	MaxConcurrency int

	// Debug enables debug output for status extraction operations
	Debug bool

	// Fetch enables fetching from origin remote before calculating ahead/behind counts
	Fetch bool

	// FetchRetries is the number of retry attempts for failed fetch operations
	FetchRetries int
}

const (
	defaultExtractTimeout  = 10 * time.Second
	defaultMaxConcurrency  = 10
	defaultFetchRetries    = 3
	maxFilesPerCategory    = 20
	thresholdSlowOperation = 100 * time.Millisecond
	exitSymbolicRefNotRef  = 1 // `git symbolic-ref --quiet` exit status when HEAD is detached
)

// debugPrintf formats the message using fmt.Sprintf, adds a "DEBUG: " prefix, and outputs it to stderr.
func debugPrintf(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	fmt.Fprintf(os.Stderr, "DEBUG: %s\n", message)
}

// DefaultOptions returns sensible default options.
func DefaultOptions() *ExtractOptions {
	return &ExtractOptions{
		Timeout:        defaultExtractTimeout,
		MaxConcurrency: defaultMaxConcurrency,
		Fetch:          true,
		FetchRetries:   defaultFetchRetries,
	}
}

// Extract retrieves Git status information for a single repository.
// On failure it returns a partial status (branch N/A, Error set) together with the error.
func Extract(ctx context.Context, repo *models.Repository, opts *ExtractOptions) (*models.GitStatus, error) {
	if opts == nil {
		opts = DefaultOptions()
	}

	if opts.Debug {
		debugPrintf("Starting status extraction for repository: %s", repo.Path)
	}

	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	startTime := time.Now()

	var (
		status *models.GitStatus
		err    error
	)
	if repo.IsBare {
		status, err = extractBare(ctx, repo.Path)
	} else {
		status, err = extractWorktree(ctx, repo.Path, opts.Debug)
	}

	if err != nil {
		partialStatus := &models.GitStatus{Branch: models.BranchUnavailable, Error: err.Error()}
		if ctx.Err() != nil {
			partialStatus.Error = "timeout"
		}

		return partialStatus, err
	}

	if opts.Debug {
		printDebugSummary(repo.Path, status, startTime)
	}

	return status, nil
}

// extractWorktree reads branch, upstream, stash and change state of a non-bare repository in one git call.
// Untracked files are requested explicitly: status.showUntrackedFiles=no hides them only from display.
func extractWorktree(ctx context.Context, repoPath string, debug bool) (*models.GitStatus, error) {
	out, err := runGit(ctx, repoPath,
		"status", "--porcelain=v2", "--branch", "--show-stash", "--untracked-files=normal", "-z")
	if err != nil {
		return nil, err
	}

	parsed, err := parsePorcelainV2(out)
	if err != nil {
		return nil, err
	}

	if debug {
		printChanges(parsed)
	}

	return parsed.gitStatus(), nil
}

// extractBare reads branch and upstream state of a bare repository, which has no working tree to inspect.
func extractBare(ctx context.Context, repoPath string) (*models.GitStatus, error) {
	status := &models.GitStatus{}

	out, err := runGit(ctx, repoPath, "symbolic-ref", "--quiet", "--short", "HEAD")
	switch {
	case err == nil:
		status.Branch = strings.TrimSpace(string(out))
	case exitCode(err) == exitSymbolicRefNotRef:
		status.Branch = detachedBranch
		status.IsDetached = true
	default:
		return nil, err
	}

	// Fails without an upstream or with an unborn HEAD: both mean nothing to compare against.
	out, err = runGit(ctx, repoPath, "rev-list", "--left-right", "--count", "HEAD...HEAD@{upstream}")
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}

		return status, nil
	}

	if _, err := fmt.Sscanf(string(out), "%d\t%d", &status.Ahead, &status.Behind); err != nil {
		return nil, fmt.Errorf("%w: rev-list count %q", errMalformedStatus, out)
	}
	status.HasRemote = true

	return status, nil
}

// printDebugSummary prints debug timing and status summary.
func printDebugSummary(repoPath string, status *models.GitStatus, startTime time.Time) {
	duration := time.Since(startTime)
	if duration > thresholdSlowOperation {
		debugPrintf("Repository %s status extraction: %dms", repoPath, duration.Milliseconds())
	}

	statusParts := []string{"branch=" + status.Branch}
	statusParts = append(statusParts, fmt.Sprintf("hasChanges=%t", status.HasChanges))
	if status.HasRemote {
		statusParts = append(statusParts, "hasRemote=true")
		if status.Ahead > 0 {
			statusParts = append(statusParts, fmt.Sprintf("ahead=%d", status.Ahead))
		}
		if status.Behind > 0 {
			statusParts = append(statusParts, fmt.Sprintf("behind=%d", status.Behind))
		}
	} else {
		statusParts = append(statusParts, "hasRemote=false")
	}
	if status.HasStashes {
		statusParts = append(statusParts, "hasStashes=true")
	}

	debugPrintf("Repository %s: %s", repoPath, strings.Join(statusParts, ", "))
}

// printChanges prints changed files per category, truncated to maxFilesPerCategory.
func printChanges(status *porcelainStatus) {
	printFileList := func(category string, files []string) {
		if len(files) == 0 {
			return
		}
		if len(files) <= maxFilesPerCategory {
			debugPrintf("%s files (%d): %s", category, len(files), strings.Join(files, ", "))

			return
		}
		debugPrintf("%s files (%d): %s", category, len(files), strings.Join(files[:maxFilesPerCategory], ", "))
		debugPrintf("...and %d more %s files", len(files)-maxFilesPerCategory, strings.ToLower(category))
	}

	printFileList("Staged", status.staged)
	printFileList("Modified", status.modified)
	printFileList("Deleted", status.deleted)
	printFileList("Intent-to-add", status.intentToAdd)
	printFileList("Unmerged", status.unmerged)
	printFileList("Untracked", status.untracked)
}

// ExtractBatch extracts Git status for multiple repositories concurrently.
func ExtractBatch(
	ctx context.Context, repos map[string]*models.Repository, opts *ExtractOptions,
) *models.BatchResult {
	if opts == nil {
		opts = DefaultOptions()
	}

	batchResult := &models.BatchResult{
		Statuses:    make(map[string]*models.GitStatus),
		FailedRepos: []string{},
	}

	if len(repos) == 0 {
		return batchResult
	}

	if opts.Fetch {
		if opts.Debug {
			debugPrintf("Starting fetch phase for %d repositories", len(repos))
		}
		fetchBatch(ctx, repos, opts, batchResult)
		if opts.Debug {
			stats := batchResult.FetchStats
			debugPrintf("Fetch complete: %d attempted, %d successful, %d skipped, %d failed",
				stats.TotalAttempted, stats.Successful, stats.Skipped, stats.Failed)
		}
	}

	type result struct {
		path   string
		status *models.GitStatus
		err    error
	}

	results := make(chan result, len(repos))
	semaphore := make(chan struct{}, opts.MaxConcurrency)

	var wg sync.WaitGroup

	for path, repo := range repos {
		if repo == nil {
			continue
		}

		wg.Go(func() {
			if ctx.Err() != nil {
				return
			}

			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				return
			}

			status, err := Extract(ctx, repo, opts)
			results <- result{path: path, status: status, err: err}
		})
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	for r := range results {
		var errMsg string

		switch {
		case r.status != nil:
			batchResult.Statuses[r.path] = r.status
			errMsg = r.status.Error
		case r.err != nil:
			errMsg = r.err.Error()
		default:
			continue
		}

		if errMsg == "" {
			batchResult.SuccessCount++

			continue
		}

		if opts.Debug {
			debugPrintf("Status extraction failed for %s: %s", r.path, errMsg)
		}
		batchResult.FailedRepos = append(batchResult.FailedRepos, r.path)
		batchResult.FailureCount++
	}

	return batchResult
}
