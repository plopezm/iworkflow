package inbound

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/bots/presentation/state"
)

type oneWorkspace struct{}

func (oneWorkspace) ListWorkspaces(context.Context) ([]outbound.WorkspaceRef, error) {
	return []outbound.WorkspaceRef{{ID: "ws-c", Name: "C", Path: "/work/c"}}, nil
}

// TestEditorShowsAWriteOnlyTickAsSeenAndWritable: a Write-only tick assigns the workspace as visible and writable.
func TestEditorShowsAWriteOnlyTickAsSeenAndWritable(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/bots/bot/b1/save", strings.NewReader("workspace_write=ws-c"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	form, err := dto.DecodeBotForm(req)
	require.NoError(t, err)
	access, err := form.WorkspaceAccess()
	require.NoError(t, err)

	uc := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Catalog: oneWorkspace{}})
	var editor state.BotForm
	require.NoError(t, (&Handlers{uc: UseCases{Workspaces: uc}}).editorWorkspaces(context.Background(), &editor, access))
	require.Len(t, editor.Workspaces, 1)
	assert.True(t, editor.Workspaces[0].Visible, "See is ticked")
	assert.True(t, editor.Workspaces[0].Write, "Write is ticked")
}
