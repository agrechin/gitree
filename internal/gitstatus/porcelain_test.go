package gitstatus

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agrechin/gitree/internal/testgit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePorcelainV2_Headers(t *testing.T) {
	tests := []struct {
		name     string
		out      string
		branch   string
		detached bool
		upstream bool
		ahead    int
		behind   int
		stashes  bool
	}{
		{name: "branch only", out: "# branch.oid abc\x00# branch.head main\x00", branch: "main"},
		{name: "unborn", out: "# branch.oid (initial)\x00# branch.head main\x00", branch: "main"},
		{name: "detached", out: "# branch.oid abc\x00# branch.head (detached)\x00", branch: "DETACHED", detached: true},
		{
			name:     "upstream with divergence",
			out:      "# branch.head feature\x00# branch.upstream origin/feature\x00# branch.ab +3 -12\x00",
			branch:   "feature",
			upstream: true,
			ahead:    3,
			behind:   12,
		},
		{
			name:   "upstream gone",
			out:    "# branch.head main\x00# branch.upstream origin/main\x00",
			branch: "main",
		},
		{name: "stash", out: "# branch.head main\x00# stash 2\x00", branch: "main", stashes: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := parsePorcelainV2([]byte(tt.out))
			require.NoError(t, err)

			status := parsed.gitStatus()
			assert.Equal(t, tt.branch, status.Branch)
			assert.Equal(t, tt.detached, status.IsDetached)
			assert.Equal(t, tt.upstream, status.HasRemote)
			assert.Equal(t, tt.ahead, status.Ahead)
			assert.Equal(t, tt.behind, status.Behind)
			assert.Equal(t, tt.stashes, status.HasStashes)
			assert.False(t, status.HasChanges)
		})
	}
}

func TestParsePorcelainV2_RejectsMalformedOutput(t *testing.T) {
	for name, out := range map[string]string{
		"missing branch":   "",
		"bad ahead/behind": "# branch.head main\x00# branch.ab 3 12\x00",
		"bad stash":        "# branch.head main\x00# stash many\x00",
		"short change":     "# branch.head main\x001 .M N...\x00",
		"unknown record":   "# branch.head main\x00x what\x00",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parsePorcelainV2([]byte(out))
			require.ErrorIs(t, err, errMalformedStatus)
		})
	}
}

// Parses what the installed git actually prints for every kind of change, including awkward file names.
func TestParsePorcelainV2_RealGitOutput(t *testing.T) {
	repoPath := testgit.Init(t, t.TempDir())
	for _, name := range []string{"modified.txt", "deleted.txt", "renamed.txt", "conflict.txt"} {
		testgit.WriteFile(t, repoPath, name, "base "+name)
	}
	testgit.Run(t, repoPath, "add", ".")
	testgit.Run(t, repoPath, "commit", "--quiet", "--message=base")

	// Unmerged path: conflicting edits on two branches.
	testgit.Run(t, repoPath, "switch", "--quiet", "--create", "other")
	testgit.WriteFile(t, repoPath, "conflict.txt", "other side")
	testgit.Run(t, repoPath, "commit", "--quiet", "--all", "--message=other")
	testgit.Run(t, repoPath, "switch", "--quiet", "main")
	testgit.WriteFile(t, repoPath, "conflict.txt", "main side")
	testgit.Run(t, repoPath, "commit", "--quiet", "--all", "--message=main")
	_, err := runGit(t.Context(), repoPath, "merge", "--quiet", "other")
	require.Error(t, err, "merge must stop on the conflict")

	testgit.WriteFile(t, repoPath, "modified.txt", "changed")
	require.NoError(t, os.Remove(filepath.Join(repoPath, "deleted.txt")))
	testgit.Run(t, repoPath, "mv", "renamed.txt", "name with spaces.txt")
	testgit.WriteFile(t, repoPath, "new\nline.txt", "untracked")
	testgit.WriteFile(t, repoPath, "planned.txt", "intent to add")
	testgit.Run(t, repoPath, "add", "--intent-to-add", "planned.txt")

	out, err := runGit(t.Context(), repoPath, "status", "--porcelain=v2", "--branch", "--show-stash", "-z")
	require.NoError(t, err)

	parsed, err := parsePorcelainV2(out)
	require.NoError(t, err)

	assert.Equal(t, "main", parsed.branch)
	assert.Equal(t, []string{"modified.txt"}, parsed.modified)
	assert.Equal(t, []string{"deleted.txt"}, parsed.deleted)
	assert.Equal(t, []string{"name with spaces.txt"}, parsed.staged)
	assert.Equal(t, []string{"conflict.txt"}, parsed.unmerged)
	assert.Equal(t, []string{"planned.txt"}, parsed.intentToAdd)
	assert.Equal(t, []string{"new\nline.txt"}, parsed.untracked)
	assert.True(t, parsed.gitStatus().HasChanges)
}

func FuzzParsePorcelainV2(f *testing.F) {
	f.Add([]byte("# branch.oid abc\x00# branch.head main\x00# branch.upstream origin/main\x00# branch.ab +1 -2\x00# stash 3\x00"))
	f.Add([]byte("# branch.head (detached)\x001 .M N... 100644 100644 100644 a b f.txt\x00? new file\x00"))
	f.Add([]byte("# branch.head main\x002 R. N... 100644 100644 100644 a b R100 new name\x00old name\x00"))
	f.Add([]byte("# branch.head main\x00u UU N... 100644 100644 100644 100644 a b c x.txt\x00"))

	// Property: any output the parser accepts converts to a GitStatus that passes model validation.
	f.Fuzz(func(t *testing.T, out []byte) {
		parsed, err := parsePorcelainV2(out)
		if err != nil {
			return
		}

		require.NoError(t, parsed.gitStatus().Validate())
	})
}
