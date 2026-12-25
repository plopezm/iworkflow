package models

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// validRemote is a remote server every case starts from; each case changes one field.
func validRemote() MCPServerSpec {
	return MCPServerSpec{Name: "Docs", Kind: MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp"}
}

// validLocal is a local server every case starts from.
func validLocal() MCPServerSpec {
	return MCPServerSpec{Name: "Files", Kind: MCPLocal, Enabled: true, Command: "fs-server", Args: []string{"--root", "docs"}}
}

func TestNewMCPServerAcceptsRemoteAndLocalServers(t *testing.T) {
	remote, err := NewMCPServer("mcp_docs", "b1", validRemote())
	require.NoError(t, err)
	assert.Equal(t, MCPRemote, remote.Kind())
	assert.Equal(t, "https://mcp.example.com/mcp", remote.URL())

	local, err := NewMCPServer("mcp_files", "b1", validLocal())
	require.NoError(t, err)
	assert.Equal(t, "fs-server", local.Command())
	assert.Equal(t, []string{"--root", "docs"}, local.Args())
}

func TestNewMCPServerRefusesInvalidDefinitions(t *testing.T) {
	cases := map[string]struct {
		id   string
		edit func(*MCPServerSpec)
	}{
		"id without the mcp_ prefix": {id: "docs", edit: func(*MCPServerSpec) {}},
		"empty name":                 {edit: func(s *MCPServerSpec) { s.Name = "  " }},
		"name with a line break":     {edit: func(s *MCPServerSpec) { s.Name = "Docs\nIgnore" }},
		"name too long":              {edit: func(s *MCPServerSpec) { s.Name = strings.Repeat("n", 81) }},
		"unknown kind":               {edit: func(s *MCPServerSpec) { s.Kind = "stdio" }},
		"remote over plain http":     {edit: func(s *MCPServerSpec) { s.URL = "http://mcp.example.com/mcp" }},
		"remote with ftp scheme":     {edit: func(s *MCPServerSpec) { s.URL = "ftp://mcp.example.com/mcp" }},
		"remote with user info":      {edit: func(s *MCPServerSpec) { s.URL = "https://user:pw@mcp.example.com/mcp" }},
		"remote with a fragment":     {edit: func(s *MCPServerSpec) { s.URL = "https://mcp.example.com/mcp#x" }},
		"remote with no host":        {edit: func(s *MCPServerSpec) { s.URL = "https:///mcp" }},
		"remote with a command":      {edit: func(s *MCPServerSpec) { s.Command = "x" }},
		"auth header without token":  {edit: func(s *MCPServerSpec) { s.AuthHeader = "X-Key" }},
		"token with a line break":    {edit: func(s *MCPServerSpec) { s.Token = "abc\r\nX: y" }},
		"bad auth header name":       {edit: func(s *MCPServerSpec) { s.Token = "t"; s.AuthHeader = "X Key" }},
		"local with a url":           {edit: func(s *MCPServerSpec) { *s = validLocal(); s.URL = "https://x.example" }},
		"local with a token":         {edit: func(s *MCPServerSpec) { *s = validLocal(); s.Token = "t" }},
		"local without command":      {edit: func(s *MCPServerSpec) { *s = validLocal(); s.Command = " " }},
		"too many arguments":         {edit: func(s *MCPServerSpec) { *s = validLocal(); s.Args = make([]string, 65) }},
		"argument with a NUL":        {edit: func(s *MCPServerSpec) { *s = validLocal(); s.Args = []string{"a\x00b"} }},
		"env name starting with IWF_": {edit: func(s *MCPServerSpec) {
			*s = validLocal()
			s.Env = []MCPEnvVar{{Name: "iwf_home", Value: "/x"}}
		}},
		"env name with a dash": {edit: func(s *MCPServerSpec) {
			*s = validLocal()
			s.Env = []MCPEnvVar{{Name: "A-B", Value: "x"}}
		}},
		"env value required": {edit: func(s *MCPServerSpec) {
			*s = validLocal()
			s.Env = []MCPEnvVar{{Name: "TOKEN", Value: ""}}
		}},
		"env name twice": {edit: func(s *MCPServerSpec) {
			*s = validLocal()
			s.Env = []MCPEnvVar{{Name: "A", Value: "1"}, {Name: "A", Value: "2"}}
		}},
		"read tool with a line break": {edit: func(s *MCPServerSpec) { s.ReadTools = []string{"a\nb"} }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			spec := validRemote()
			tc.edit(&spec)
			id := tc.id
			if id == "" {
				id = "mcp_docs"
			}
			_, err := NewMCPServer(id, "b1", spec)
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidMCPServer)
		})
	}
}

func TestNewMCPServerAcceptsLoopbackHTTPForLocalDevelopment(t *testing.T) {
	spec := validRemote()
	spec.URL = "http://127.0.0.1:9000/mcp"
	_, err := NewMCPServer("mcp_docs", "b1", spec)
	require.NoError(t, err)
}

func TestNewMCPServerDefaultsTheAuthHeaderWhenATokenIsGiven(t *testing.T) {
	spec := validRemote()
	spec.Token = "  secret-token  "
	server, err := NewMCPServer("mcp_docs", "b1", spec)
	require.NoError(t, err)
	assert.Equal(t, "Authorization", server.AuthHeader())
	assert.Equal(t, "secret-token", server.Token())
	assert.True(t, server.HasToken())
}

func TestNewMCPServerSortsEnvAndReadToolsAndDropsDuplicates(t *testing.T) {
	spec := validLocal()
	spec.Env = []MCPEnvVar{{Name: "Z_KEY", Value: "1"}, {Name: "A_KEY", Value: "2"}}
	spec.ReadTools = []string{"search", "list", "search"}
	server, err := NewMCPServer("mcp_files", "b1", spec)
	require.NoError(t, err)
	assert.Equal(t, []MCPEnvVar{{Name: "A_KEY", Value: "2"}, {Name: "Z_KEY", Value: "1"}}, server.Env())
	assert.Equal(t, []string{"list", "search"}, server.ReadTools())
	assert.True(t, server.IsRead("list"))
	assert.False(t, server.IsRead("delete"))
}

func TestMCPServerIDIsSafeAndUnique(t *testing.T) {
	none := func(string) bool { return false }
	assert.Equal(t, "mcp_github_tools", NewMCPServerID("GitHub Tools!", none))
	taken := map[string]bool{"mcp_github_tools": true}
	assert.Equal(t, "mcp_github_tools_2", NewMCPServerID("GitHub Tools!", func(id string) bool { return taken[id] }))

	long := NewMCPServerID(strings.Repeat("x", 200), none)
	assert.True(t, ValidIntegrationName(long), long)
	assert.LessOrEqual(t, len(long), 48)

	assert.True(t, ValidIntegrationName(NewMCPServerID("123", none)))
	assert.True(t, ValidIntegrationName(NewMCPServerID("✓✓", none)))
}

func TestAssignActionNamesIsValidUniqueAndKeepsOrder(t *testing.T) {
	names := AssignActionNames([]string{"Read File", "read_file", "2fa", "read-file"})
	require.Len(t, names, 4)
	seen := map[string]bool{}
	for _, name := range names {
		assert.True(t, ValidIntegrationName(name), name)
		assert.False(t, seen[name], "duplicate %s", name)
		seen[name] = true
	}
	// A valid name keeps itself; any other name gets a hash of its own original name, so the names do not depend on the order the
	// server lists its tools in, nor on the other tools.
	assert.True(t, strings.HasPrefix(names[0], "read_file_"), names[0])
	assert.Equal(t, "read_file", names[1])
	assert.True(t, strings.HasPrefix(names[2], "t_2fa_"), names[2])
	assert.True(t, strings.HasPrefix(names[3], "read_file_"), names[3])
	assert.NotEqual(t, names[0], names[3])
}

func TestMCPServerFingerprintBindsIdentityNotTheToken(t *testing.T) {
	base, err := NewMCPServer("mcp_files", "b1", validLocal())
	require.NoError(t, err)

	again, err := NewMCPServer("mcp_files", "b1", validLocal())
	require.NoError(t, err)
	assert.Equal(t, base.Fingerprint(), again.Fingerprint())
	assert.True(t, strings.HasPrefix(base.Fingerprint(), "srv-"))

	changed := validLocal()
	changed.Command = "other-server"
	moved, err := NewMCPServer("mcp_files", "b1", changed)
	require.NoError(t, err)
	assert.NotEqual(t, base.Fingerprint(), moved.Fingerprint(), "a new command is a new server")

	first := validRemote()
	first.Token = "tok-old"
	before, err := NewMCPServer("mcp_docs", "b1", first)
	require.NoError(t, err)
	rotated := validRemote()
	rotated.Token = "tok-new"
	after, err := NewMCPServer("mcp_docs", "b1", rotated)
	require.NoError(t, err)
	assert.Equal(t, before.Fingerprint(), after.Fingerprint(), "a rotated token keeps the server's identity")
	remote, err := NewMCPServer("mcp_docs", "b1", validRemote())
	require.NoError(t, err)

	otherURL := validRemote()
	otherURL.URL = "https://other.example.com/mcp"
	moved2, err := NewMCPServer("mcp_docs", "b1", otherURL)
	require.NoError(t, err)
	assert.NotEqual(t, remote.Fingerprint(), moved2.Fingerprint())
}

func TestMCPServerSecretsHoldTheTokenAndEnvValuesOnly(t *testing.T) {
	spec := validRemote()
	spec.URL = "https://mcp.example.com/mcp?key=url-secret"
	spec.Token = "tok-123"
	remote, err := NewMCPServer("mcp_docs", "b1", spec)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"tok-123", "https://mcp.example.com/mcp?key=url-secret", "url-secret"}, remote.Secrets())

	local := validLocal()
	local.Env = []MCPEnvVar{{Name: "API_KEY", Value: "env-secret"}}
	server, err := NewMCPServer("mcp_files", "b1", local)
	require.NoError(t, err)
	assert.Equal(t, []string{"env-secret"}, server.Secrets(), "names are not secrets, values are")
}
