package models

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

func TestMCPServerFingerprintFollowsItsRevision(t *testing.T) {
	server, err := NewMCPServer("mcp_docs", "b1", validRemote())
	require.NoError(t, err)
	first, err := server.WithRevision("rev-1")
	require.NoError(t, err)
	same, err := server.WithRevision("rev-1")
	require.NoError(t, err)
	next, err := server.WithRevision("rev-2")
	require.NoError(t, err)

	assert.Equal(t, "rev-1", first.Revision())
	assert.Equal(t, first.Fingerprint(), same.Fingerprint())
	assert.NotEqual(t, first.Fingerprint(), next.Fingerprint(), "a new revision is a new identity, so the grants on the old one stop applying")
}

func TestMCPServerFingerprintHoldsNoSecretValues(t *testing.T) {
	firstSpec := validLocal()
	firstSpec.Env = []MCPEnvVar{{Name: "API_KEY", Value: "env-value-one"}}
	secondSpec := validLocal()
	secondSpec.Env = []MCPEnvVar{{Name: "API_KEY", Value: "env-value-two"}}
	first, err := NewMCPServer("mcp_files", "b1", firstSpec)
	require.NoError(t, err)
	second, err := NewMCPServer("mcp_files", "b1", secondSpec)
	require.NoError(t, err)
	first, err = first.WithRevision("rev-1")
	require.NoError(t, err)
	second, err = second.WithRevision("rev-1")
	require.NoError(t, err)
	assert.Equal(t, first.Fingerprint(), second.Fingerprint(), "the values are left out: the revision, not the value, marks a change")

	remoteFirst := validRemote()
	remoteFirst.URL = "https://mcp.example.com/mcp?key=url-value-one"
	remoteSecond := validRemote()
	remoteSecond.URL = "https://mcp.example.com/mcp?key=url-value-two"
	a, err := NewMCPServer("mcp_docs", "b1", remoteFirst)
	require.NoError(t, err)
	b, err := NewMCPServer("mcp_docs", "b1", remoteSecond)
	require.NoError(t, err)
	a, err = a.WithRevision("rev-1")
	require.NoError(t, err)
	b, err = b.WithRevision("rev-1")
	require.NoError(t, err)
	assert.Equal(t, a.Fingerprint(), b.Fingerprint(), "a query value of the URL is a secret too")
}

func TestWithRevisionRefusesAnEmptyOrUnsafeRevision(t *testing.T) {
	server, err := NewMCPServer("mcp_docs", "b1", validRemote())
	require.NoError(t, err)
	for _, revision := range []string{"", "rev 1", "rev;1", strings.Repeat("r", 65)} {
		_, err := server.WithRevision(revision)
		assert.ErrorIs(t, err, berrors.ErrInvalidMCPServer, revision)
	}
	_, err = server.WithRevision("5f1c2d7e-9a3b-4c6d-8e2f-1a0b9c8d7e6f")
	assert.NoError(t, err)
}
