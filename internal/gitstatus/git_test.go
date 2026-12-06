package gitstatus

import (
	"strings"
	"testing"

	"github.com/agrechin/gitree/internal/testgit"
	"github.com/stretchr/testify/assert"
)

// Differential test against the installed git: every variable git itself clears when it switches repositories
// must be either stripped by gitree or deliberately kept as configuration.
func TestIsRepoSelector_CoversGitLocalEnvVars(t *testing.T) {
	keptConfiguration := map[string]bool{"GIT_CONFIG_PARAMETERS": true, "GIT_CONFIG_COUNT": true}

	for name := range strings.FieldsSeq(testgit.Run(t, t.TempDir(), "rev-parse", "--local-env-vars")) {
		assert.NotEqual(t, keptConfiguration[name], isRepoSelector(name),
			"%s must be either stripped as a repository selector or kept as configuration", name)
	}
}
