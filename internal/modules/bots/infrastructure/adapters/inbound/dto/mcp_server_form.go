package dto

import (
	"fmt"
	"net/http"
	"strings"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// MCPServerForm is the form of the MCP server editor. ID names the stored server being edited, empty for a new one. The text is
// kept as typed: the use cases validate it. ReadTools are the read marks the form carries, so an edit keeps them.
type MCPServerForm struct {
	ID           string
	Name         string
	Kind         string
	Enabled      bool
	URL          string
	AuthHeader   string
	Token        string
	ClearToken   bool
	Command      string
	Args         string
	Env          string
	ConfirmLocal bool
	ReadTools    []string
}

// DecodeMCPServerForm reads the server form of the request. A malformed body is the only error.
func DecodeMCPServerForm(r *http.Request) (MCPServerForm, error) {
	if err := r.ParseForm(); err != nil {
		return MCPServerForm{}, fmt.Errorf("read the MCP server form: %w", err)
	}
	return MCPServerForm{
		ID:           strings.TrimSpace(r.PostForm.Get("id")),
		Name:         strings.TrimSpace(r.PostForm.Get("name")),
		Kind:         strings.TrimSpace(r.PostForm.Get("kind")),
		Enabled:      r.PostForm.Get("enabled") != "",
		URL:          strings.TrimSpace(r.PostForm.Get("url")),
		AuthHeader:   strings.TrimSpace(r.PostForm.Get("auth_header")),
		Token:        strings.TrimSpace(r.PostForm.Get("token")),
		ClearToken:   r.PostForm.Get("clear_token") != "",
		Command:      strings.TrimSpace(r.PostForm.Get("command")),
		Args:         r.PostForm.Get("args"),
		Env:          r.PostForm.Get("env"),
		ConfirmLocal: r.PostForm.Get("confirm_local") != "",
		ReadTools:    r.PostForm["read_tool"],
	}, nil
}

// DecodeMCPReadTools reads the tool names the user marked as read on a server's tools. A malformed body is the only error.
func DecodeMCPReadTools(r *http.Request) ([]string, error) {
	if err := r.ParseForm(); err != nil {
		return nil, fmt.Errorf("read the read marks: %w", err)
	}
	return r.PostForm["read_tool"], nil
}

// Input is the server the form describes. A local server takes the command, its arguments and its environment, a remote one the
// URL, the token and its header; the fields of the other kind are left out. An empty token or environment value keeps the stored
// one (see the use cases).
func (f MCPServerForm) Input(botID string) application.MCPServerInput {
	spec := models.MCPServerSpec{Name: f.Name, Kind: models.MCPKind(f.Kind), Enabled: f.Enabled, ReadTools: f.ReadTools}
	if spec.Kind == models.MCPLocal {
		spec.Command = f.Command
		spec.Args = splitMCPLines(f.Args)
		spec.Env = parseMCPEnv(f.Env)
	} else {
		spec.URL = f.URL
		spec.AuthHeader = f.AuthHeader
		spec.Token = f.Token
	}
	return application.MCPServerInput{BotID: botID, ID: f.ID, Spec: spec, ClearToken: f.ClearToken, ConfirmLocal: f.ConfirmLocal}
}

// splitMCPLines reads one argument per line, as typed: spaces stay part of an argument and an empty line inside the list is an empty
// argument. The line breaks at the end of the text, and their empty lines, are not arguments.
func splitMCPLines(text string) []string {
	text = strings.TrimRight(text, "\r\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

// parseMCPEnv reads one NAME=VALUE per line. A line without "=" is a name with no value, which keeps the stored value.
func parseMCPEnv(text string) []models.MCPEnvVar {
	var out []models.MCPEnvVar
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, value, _ := strings.Cut(line, "=")
		out = append(out, models.MCPEnvVar{Name: strings.TrimSpace(name), Value: value})
	}
	return out
}
