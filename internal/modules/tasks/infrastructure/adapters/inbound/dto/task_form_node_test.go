package dto_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
)

// The run-on field is mapped to the task whether or not the advanced options are open: the selector is the user's
// explicit choice, and an empty field is this PC.
func TestTaskFormMapsTheRunOnFieldToTheTask(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		node         string
		showAdvanced bool
		want         string
	}{
		{name: "a chosen node", node: "node-ana", want: "node-ana"},
		{name: "a chosen node is trimmed", node: "  node-ana ", want: "node-ana"},
		{name: "a chosen node counts with the advanced options closed", node: "node-ana", showAdvanced: false, want: "node-ana"},
		{name: "an empty field is this PC", node: "", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			form := dto.TaskForm{WorkspaceID: uuid.NewString(), Title: "t", Prompt: "p", Node: tc.node, ShowAdvanced: tc.showAdvanced}

			created, _, err := form.ToNewTask()
			require.NoError(t, err)
			assert.Equal(t, tc.want, created.NodeID)

			updated, err := form.ToUpdate(0)
			require.NoError(t, err)
			assert.Equal(t, tc.want, updated.NodeID)
		})
	}
}

// The browser sends the field as node_id.
func TestParseTaskFormReadsTheNodeID(t *testing.T) {
	t.Parallel()
	values := url.Values{"workspace_id": {uuid.NewString()}, "prompt": {"p"}, "node_id": {"node-ana"}}
	request := httptest.NewRequest(http.MethodPost, "/board/tasks", strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	form, err := dto.ParseTaskForm(httptest.NewRecorder(), request)

	require.NoError(t, err)
	assert.Equal(t, "node-ana", form.Node)
}
