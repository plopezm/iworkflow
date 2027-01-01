package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The poll of the editor may replace the whole form, textarea included. The marker lets poll_guard.js refuse such a reply
// when the user typed after the poll was sent, so the text typed is never overwritten.
func TestEditorPollCarriesTheTypedTextGuard(t *testing.T) {
	t.Parallel()
	view := state.FileEditor{Scope: "sc1", TaskID: editTaskID, Path: "a.go", Content: "x", Digest: state.ContentDigest("x")}

	html := renderIn(t, i18n.En, components.TaskFileEditor(view))

	tag := startTagOf(t, html, `hx-trigger="every 2s"`)
	assert.Contains(t, tag, "data-poll-guard", "the poll must be guarded against replacing typed text")
	assert.Contains(t, tag, `hx-swap="morph:innerHTML"`)
}
