package dto

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

// TestBotFormReadsTheWorkspacesAndTheirWriteFlag: a workspace is assigned when its box is ticked, and it is writable only when
// its write box is ticked too. A write box without its visible box is ignored: a workspace is never writable without being seen.
func TestBotFormReadsTheWorkspacesAndTheirWriteFlag(t *testing.T) {
	body := "name=Ana&workspace=ws-a&workspace=ws-b&workspace_write=ws-b&workspace_write=ws-c"
	req := httptest.NewRequest(http.MethodPost, "/bots/bot/b1/save", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	form, err := DecodeBotForm(req)
	require.NoError(t, err)
	access, err := form.WorkspaceAccess()

	require.NoError(t, err)
	wsA, err := models.NewWorkspaceAccess("ws-a", false)
	require.NoError(t, err)
	wsB, err := models.NewWorkspaceAccess("ws-b", true)
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{wsA, wsB}, access)
}

func TestBotFormWithoutWorkspacesAssignsNone(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/bots/bot/b1/save", strings.NewReader("name=Ana"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	form, err := DecodeBotForm(req)
	require.NoError(t, err)
	access, err := form.WorkspaceAccess()

	require.NoError(t, err)
	assert.Empty(t, access, "a form without the workspace boxes leaves no workspace assigned")
}
