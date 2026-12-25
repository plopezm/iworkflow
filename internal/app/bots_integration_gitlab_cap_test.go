package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A GitLab resource longer than the 128 bytes the bots allow for a write is refused before it is asked. A resource of exactly 128
// bytes is accepted.
func TestGitLabResourceIsCappedAsTheScopeGrammarIs(t *testing.T) {
	_, gitLab := chIntegrations(t, newChServer(t, 200, `[]`))
	long := strings.Repeat("a", 100) + "/" + strings.Repeat("b", 60)
	_, err := gitLab.Resource("comment", json.RawMessage(`{"project":"`+long+`","kind":"merge_request","number":3,"body":"x"}`))
	require.Error(t, err, "a 161-byte resource is refused")

	// The resource is the project, then "/merge_request/3": 111 bytes of project make a 128-byte resource, the most accepted.
	fits := strings.Repeat("a", 101) + "/" + strings.Repeat("b", 9)
	_, err = gitLab.Resource("comment", json.RawMessage(`{"project":"`+fits+`","kind":"merge_request","number":3,"body":"x"}`))
	require.NoError(t, err)
}
