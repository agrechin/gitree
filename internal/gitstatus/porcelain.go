package gitstatus

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/agrechin/gitree/internal/models"
)

// Field counts of porcelain v2 change records, path included (see git-status(1), "Porcelain Format Version 2").
const (
	ordinaryFields = 9  // 1 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <path>
	renameFields   = 10 // 2 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <X><score> <path>, then <origPath> as its own record
	unmergedFields = 11 // u <XY> <sub> <m1> <m2> <m3> <mW> <h1> <h2> <h3> <path>
	xyLen          = 2
	detachedHead   = "(detached)"
	detachedBranch = "DETACHED"
)

var errMalformedStatus = errors.New("malformed git status output")

// porcelainStatus is the parsed output of `git status --porcelain=v2 --branch --show-stash -z`.
type porcelainStatus struct {
	branch      string // branch name, or "(detached)"
	hasUpstream bool   // the upstream branch exists, so ahead/behind are known
	ahead       int
	behind      int
	stashes     int
	changes     int // every change record; the path lists below only feed debug output
	staged      []string
	modified    []string
	deleted     []string
	intentToAdd []string
	unmerged    []string
	untracked   []string
}

// hasChanges reports whether the index or the working tree differs from HEAD.
// It counts records rather than categorized paths, so a status code gitree does not categorize still counts.
func (p *porcelainStatus) hasChanges() bool {
	return p.changes > 0
}

// gitStatus converts the parsed output to the display model.
func (p *porcelainStatus) gitStatus() *models.GitStatus {
	status := &models.GitStatus{
		Branch:     p.branch,
		HasRemote:  p.hasUpstream,
		Ahead:      p.ahead,
		Behind:     p.behind,
		HasStashes: p.stashes > 0,
		HasChanges: p.hasChanges(),
	}
	if p.branch == detachedHead {
		status.Branch = detachedBranch
		status.IsDetached = true
	}

	return status
}

// parsePorcelainV2 parses NUL-terminated porcelain v2 records with branch and stash headers.
func parsePorcelainV2(out []byte) (*porcelainStatus, error) {
	status := &porcelainStatus{}
	records := strings.Split(string(bytes.TrimSuffix(out, []byte{0})), "\x00")

	for i := 0; i < len(records); i++ {
		record := records[i]
		if record == "" {
			continue
		}

		var err error
		switch record[0] {
		case '#':
			err = status.parseHeader(record)
		case '1':
			err = status.parseChange(record, ordinaryFields)
		case '2':
			err = status.parseChange(record, renameFields)
			i++ // the original path follows as a separate record
		case 'u':
			var path string
			path, err = changePath(record, unmergedFields)
			status.unmerged = append(status.unmerged, path)
			status.changes++
		case '?':
			status.untracked = append(status.untracked, strings.TrimPrefix(record, "? "))
			status.changes++
		case '!':
			// Ignored files are only listed with --ignored.
		default:
			err = fmt.Errorf("%w: unknown record %q", errMalformedStatus, record)
		}

		if err != nil {
			return nil, err
		}
	}

	if status.branch == "" {
		return nil, fmt.Errorf("%w: missing branch.head header", errMalformedStatus)
	}

	return status, nil
}

// parseHeader parses a "# <key> <value>" header line.
func (p *porcelainStatus) parseHeader(record string) error {
	key, value, _ := strings.Cut(strings.TrimPrefix(record, "# "), " ")

	switch key {
	case "branch.head":
		p.branch = value
	case "branch.ab":
		var ahead, behind int
		if _, err := fmt.Sscanf(value, "+%d -%d", &ahead, &behind); err != nil || ahead < 0 || behind < 0 {
			return fmt.Errorf("%w: invalid branch.ab %q", errMalformedStatus, value)
		}
		p.ahead, p.behind, p.hasUpstream = ahead, behind, true
	case "stash":
		count, err := strconv.Atoi(value)
		if err != nil || count < 0 {
			return fmt.Errorf("%w: invalid stash count %q", errMalformedStatus, value)
		}
		p.stashes = count
	}

	return nil
}

// parseChange records an ordinary or renamed entry in every category its XY code matches.
func (p *porcelainStatus) parseChange(record string, fields int) error {
	path, err := changePath(record, fields)
	if err != nil {
		return err
	}
	p.changes++

	xy := record[2 : 2+xyLen]
	if xy[0] != '.' {
		p.staged = append(p.staged, path)
	}

	switch xy[1] {
	case 'M', 'T':
		p.modified = append(p.modified, path)
	case 'D':
		p.deleted = append(p.deleted, path)
	case 'A': // intent-to-add: `git add -N`
		p.intentToAdd = append(p.intentToAdd, path)
	}

	return nil
}

// changePath validates a change record and returns its path, the last field, which may contain spaces.
func changePath(record string, fields int) (string, error) {
	parts := strings.SplitN(record, " ", fields)
	if len(parts) != fields || len(parts[1]) != xyLen || parts[fields-1] == "" {
		return "", fmt.Errorf("%w: invalid change record %q", errMalformedStatus, record)
	}

	return parts[fields-1], nil
}
