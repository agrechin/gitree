package models

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fatih/color"
)

const maxCommitsToCount = 99

// BranchUnavailable is the branch placeholder used when the status cannot be determined.
const BranchUnavailable = "N/A"

// Package-level color functions for status formatting.
//
//nolint:gochecknoglobals // These are immutable color functions, safe for concurrent use.
var (
	grayColor   = color.New(color.FgHiBlack, color.Bold).SprintFunc()
	yellowColor = color.New(color.FgYellow, color.Bold).SprintFunc()
	greenColor  = color.New(color.FgGreen, color.Bold).SprintFunc()
	redColor    = color.New(color.FgRed, color.Bold).SprintFunc()
)

// Repository represents a Git repository discovered during directory scanning.
type Repository struct {
	Path       string     // Absolute file system path to the repository directory
	Name       string     // Base name of the repository directory
	IsBare     bool       // Whether the repository is a bare repository
	IsSymlink  bool       // Whether the repository was reached via a symbolic link
	GitStatus  *GitStatus // Current Git status information (nil if error occurred)
	Error      error      // Error encountered during processing
	HasTimeout bool       // Whether Git operations timed out
}

var (
	errScanResultValidation = errors.New("scan result validation error")
	errRepositoryValidation = errors.New("repository validation error")
)

// Validate checks if the Repository meets all validation rules.
func (r *Repository) Validate() error {
	if r.Path == "" {
		return fmt.Errorf("path cannot be empty: %w", errRepositoryValidation)
	}
	if !filepath.IsAbs(r.Path) {
		return fmt.Errorf("path must be absolute: %w", errRepositoryValidation)
	}
	if r.Name == "" {
		return fmt.Errorf("name cannot be empty: %w", errRepositoryValidation)
	}
	if r.IsBare && r.GitStatus != nil && r.GitStatus.HasChanges {
		return fmt.Errorf("bare repository cannot have uncommitted changes: %w", errRepositoryValidation)
	}

	return nil
}

// GitStatus represents the Git status information for a repository.
type GitStatus struct {
	Branch     string // Current branch name or "DETACHED" if HEAD is detached
	IsDetached bool   // Whether HEAD is in detached state
	HasRemote  bool   // Whether the current branch tracks an existing upstream branch
	Ahead      int    // Number of commits ahead of remote
	Behind     int    // Number of commits behind remote
	HasStashes bool   // Whether repository has stashed changes
	HasChanges bool   // Whether repository has uncommitted changes
	Error      string // Partial error message if some status info couldn't be retrieved
	FetchError string // Error from fetch operation (separate from status extraction error)
}

var errGitStatusValidation = errors.New("git status validation error")

// Validate checks if the GitStatus meets all validation rules.
func (g *GitStatus) Validate() error {
	if g.Branch == "" {
		return fmt.Errorf("branch cannot be empty: %w", errGitStatusValidation)
	}
	if g.IsDetached && g.Branch != "DETACHED" {
		return fmt.Errorf("detached HEAD must have branch = 'DETACHED': %w", errGitStatusValidation)
	}
	if !g.HasRemote && (g.Ahead != 0 || g.Behind != 0) {
		return fmt.Errorf("no remote but ahead/behind counts are non-zero: %w", errGitStatusValidation)
	}
	if g.Ahead < 0 || g.Behind < 0 {
		return fmt.Errorf("ahead/behind counts cannot be negative: %w", errGitStatusValidation)
	}

	return nil
}

// IsStandardStatus returns true if the repository is in a standard state.
func (g *GitStatus) IsStandardStatus() bool {
	// Standard state: on main/master, in sync with remote, no stashes, no changes, no errors
	return (g.Branch == "main" || g.Branch == "master") && //nolint:goconst // "main" and "master" are domain literals
		g.HasRemote &&
		g.Ahead == 0 &&
		g.Behind == 0 &&
		!g.HasStashes &&
		!g.HasChanges &&
		g.Error == "" &&
		g.FetchError == ""
}

// Format returns the formatted Git status string for display with colorization.
func (g *GitStatus) Format() string {
	// Examples (with colors disabled):
	//   - [[ main ]] - On main, in sync with remote, no changes (gray brackets)
	//   - [[ main | ↑2 ↓1 ]] - 2 commits ahead, 1 behind (yellow brackets)
	//   - [[ develop | $ * ]] - Has stashes and uncommitted changes (yellow brackets)
	//   - [[ DETACHED ]] - Detached HEAD state (yellow brackets)
	//   - [[ main | ○ ]] - No upstream branch tracked (yellow brackets)
	//   - [[ main | error ]] - Partial error retrieving status (yellow brackets)
	//   - [[ main | fetch-err ]] - Fetch from origin failed (yellow brackets)
	//   - [[ N/A | error ]] - Error retrieving status (N/A and error are red, yellow brackets)
	var parts []string

	// Branch: gray for main/master, red for N/A, yellow otherwise
	switch g.Branch {
	case "main", "master":
		parts = append(parts, grayColor(g.Branch))
	case BranchUnavailable:
		parts = append(parts, redColor(g.Branch))
	default:
		parts = append(parts, yellowColor(g.Branch))
	}

	// Ahead/Behind: green/red, or gray no-remote indicator
	if g.HasRemote {
		parts = append(parts, g.formatAheadBehind()...)
	} else if g.Error == "" {
		// Only show no-remote indicator if there's no error
		parts = append(parts, yellowColor("○"))
	}

	// Stashes: red
	if g.HasStashes {
		parts = append(parts, redColor("$"))
	}

	// Uncommitted changes: red
	if g.HasChanges {
		parts = append(parts, redColor("*"))
	}

	// Error indicator: red (added as status indicator)
	if g.Error != "" {
		parts = append(parts, redColor("error"))
	}

	// Fetch error indicator: red (separate from status extraction error)
	if g.FetchError != "" {
		parts = append(parts, redColor("fetch-err"))
	}

	// Build result with brackets (yellow for non-standard status, gray for standard) and separator
	bracketColor := grayColor
	if !g.IsStandardStatus() {
		bracketColor = yellowColor
	}

	var result string
	if len(parts) == 1 {
		// Only branch, no separator needed
		result = bracketColor("[[") + " " + parts[0] + " " + bracketColor("]]")
	} else {
		// Branch + status indicators, use separator
		separator := " " + grayColor("|") + " "
		statusParts := strings.Join(parts[1:], " ")
		result = bracketColor("[[") + " " + parts[0] + separator + statusParts + " " + bracketColor("]]")
	}

	return result
}

// formatAheadBehind returns formatted ahead/behind indicators.
func (g *GitStatus) formatAheadBehind() []string {
	var parts []string

	if g.Ahead > 0 && g.Ahead <= maxCommitsToCount {
		parts = append(parts, greenColor(fmt.Sprintf("↑%d", g.Ahead)))
	}
	if g.Ahead > maxCommitsToCount {
		parts = append(parts, greenColor(fmt.Sprintf("↑%d+", maxCommitsToCount)))
	}
	if g.Behind > 0 && g.Behind <= maxCommitsToCount {
		parts = append(parts, redColor(fmt.Sprintf("↓%d", g.Behind)))
	}
	if g.Behind > maxCommitsToCount {
		parts = append(parts, redColor(fmt.Sprintf("↓%d+", maxCommitsToCount)))
	}

	return parts
}

// TreeNode represents a node in the hierarchical tree structure.
type TreeNode struct {
	Repository   *Repository // The repository at this tree node
	Depth        int         // Depth level in the tree (0 = root)
	IsLast       bool        // Whether this is the last child of its parent
	Children     []*TreeNode // Child nodes (nested repositories)
	RelativePath string      // Path relative to scan root
}

var errTreeNodeValidation = errors.New("tree node validation error")

// Validate checks if the TreeNode meets all validation rules.
func (t *TreeNode) Validate() error {
	if t.Repository == nil {
		return fmt.Errorf("repository cannot be nil: %w", errTreeNodeValidation)
	}
	if t.Depth < 0 {
		return fmt.Errorf("depth cannot be negative: %d: %w", t.Depth, errTreeNodeValidation)
	}
	if t.RelativePath == "" {
		return fmt.Errorf("relative path cannot be empty: %s: %w", t.Repository.Path, errTreeNodeValidation)
	}

	return nil
}

// AddChild adds a child node to this tree node and sets the child's depth.
func (t *TreeNode) AddChild(child *TreeNode) {
	child.Depth = t.Depth + 1
	t.Children = append(t.Children, child)
}

// SortChildren sorts the children alphabetically by repository name
// and updates the IsLast flag for the last child.
func (t *TreeNode) SortChildren() {
	sort.Slice(t.Children, func(i, j int) bool {
		return t.Children[i].Repository.Name < t.Children[j].Repository.Name
	})
	// Update IsLast flags
	for i, child := range t.Children {
		child.IsLast = (i == len(t.Children)-1)
	}
}

// ScanResult represents the complete result of a directory scan operation.
type ScanResult struct {
	RootPath     string        // Absolute path where scan started
	Repositories []*Repository // All repositories found during scan
	TotalScanned int           // Total number of directories scanned
	TotalRepos   int           // Total number of Git repositories found
	Errors       []error       // Collection of non-fatal errors
	Duration     time.Duration // Time taken to complete scan
}

// Validate checks if the ScanResult meets all validation rules.
func (s *ScanResult) Validate() error {
	if s.RootPath == "" {
		return fmt.Errorf("root path cannot be empty: %w", errScanResultValidation)
	}
	if !filepath.IsAbs(s.RootPath) {
		return fmt.Errorf("root path must be absolute: %s: %w", s.RootPath, errScanResultValidation)
	}
	if s.Repositories == nil {
		return fmt.Errorf("repositories slice cannot be nil: %w", errScanResultValidation)
	}
	if s.TotalRepos != len(s.Repositories) {
		return fmt.Errorf("total repos mismatch: %d != %d: %w", s.TotalRepos, len(s.Repositories), errScanResultValidation)
	}
	if s.TotalScanned < s.TotalRepos {
		return fmt.Errorf("total scanned < total repos: %d < %d: %w", s.TotalScanned, s.TotalRepos, errScanResultValidation)
	}
	if s.Duration < 0 {
		return fmt.Errorf("duration cannot be negative: %w", errScanResultValidation)
	}

	return nil
}

// HasErrors returns true if there are non-fatal errors in the scan result.
func (s *ScanResult) HasErrors() bool {
	return len(s.Errors) > 0
}

// SuccessRate returns the ratio of successful repositories to total repositories.
// Returns 1.0 if there are no repositories.
func (s *ScanResult) SuccessRate() float64 {
	if s.TotalRepos == 0 {
		return 1.0
	}

	reposWithErrors := 0
	for _, repo := range s.Repositories {
		if repo.Error != nil || repo.HasTimeout {
			reposWithErrors++
		}
	}

	return float64(s.TotalRepos-reposWithErrors) / float64(s.TotalRepos)
}
