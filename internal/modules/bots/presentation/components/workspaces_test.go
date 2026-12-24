package components

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Every label of the workspace section is written in all five languages, and each translation is its own text.
func TestWorkspaceLabelsAreTranslatedInEveryLanguage(t *testing.T) {
	labels := map[string]i18n.Msg{
		"msgBotWorkspaces":     msgBotWorkspaces,
		"msgBotWorkspacesHint": msgBotWorkspacesHint,
		"msgNoWorkspaces":      msgNoWorkspaces,
		"msgWorkspaceSee":      msgWorkspaceSee,
		"msgWorkspaceWrite":    msgWorkspaceWrite,
		"msgWorkspaceRefused":  msgWorkspaceRefused,
	}
	for name, label := range labels {
		for code, text := range map[string]string{"en": label.En, "es": label.Es, "zh": label.Zh, "de": label.De, "fr": label.Fr} {
			assert.NotEmpty(t, text, "%s has no %s text", name, code)
		}
		assert.NotEqual(t, label.En, label.Es, "%s is translated to Spanish", name)
		assert.NotEqual(t, label.En, label.Zh, "%s is translated to Chinese", name)
		assert.NotEqual(t, label.En, label.De, "%s is translated to German", name)
		assert.NotEqual(t, label.En, label.Fr, "%s is translated to French", name)
	}
}

// TestBotEditorOffersTheWorkspacesWithTheirModes: each registered workspace has a See box and a Write box. A visible workspace
// shows its boxes as the assignment says; a refused one has no boxes, so it cannot be sent. A new bot has no workspace section.
func TestBotEditorOffersTheWorkspacesWithTheirModes(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang=en"))
	form := state.BotForm{
		Existing: true, Name: "Ana", ChatProviderID: "p", ChatModel: "m", Workdir: "/w",
		Workspaces: []state.WorkspaceOption{
			{ID: "ws-a", Name: "Alpha", Path: "/home/u/alpha", Visible: true, Write: false},
			{ID: "ws-b", Name: "Beta", Path: "/home/u/beta", Visible: true, Write: true},
			{ID: "ws-home", Name: "Home", Path: "/home/u", Refused: true},
		},
	}
	var out bytes.Buffer
	require.NoError(t, BotEditor(form, nil, "/save", "#target", "/cancel", "k").Render(ctx, &out))
	html := out.String()

	assert.Equal(t, 2, strings.Count(html, `name="workspace"`), "one See box per workspace that can be given")
	assert.Equal(t, 2, strings.Count(html, `name="workspace_write"`), "one Write box per workspace that can be given")
	assert.Equal(t, 2, strings.Count(html, `value="ws-b" checked`), "Beta is seen and writable: both its boxes are ticked")
	assert.Equal(t, 1, strings.Count(html, `value="ws-a" checked`), "Alpha is seen and read-only: only its See box is ticked")
	assert.NotContains(t, html, `value="ws-home"`, "a refused workspace has no box, so it is never sent")
	assert.Contains(t, html, msgWorkspaceRefused.En)

	fresh := form
	fresh.Existing = false
	out.Reset()
	require.NoError(t, BotEditor(fresh, nil, "/save", "#target", "/cancel", "k").Render(ctx, &out))
	assert.NotContains(t, out.String(), `name="workspace"`, "the editor of a new bot assigns no workspace")
}
