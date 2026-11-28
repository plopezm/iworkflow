package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/components"
)

// The stack listens to the page stream's toast events and appends each toast, so the swap is beforeend and the
// stack is not morphed (the morph rule of periodic refreshes does not apply to an append-only list).
func TestToastStackAppendsTheLiveToastEvents(t *testing.T) {
	t.Parallel()
	html := renderHTML(t, components.ToastStack())

	require.Contains(t, html, `id="toasts"`)
	assert.Contains(t, html, `sse-swap="toast"`)
	assert.Equal(t, "toast", components.ToastEventName)
	assert.Contains(t, html, `hx-swap="beforeend"`)
	assert.NotContains(t, html, "morph", "the stack is append-only: no morph")
}

// A toast rendered for the stream escapes its text, so the agent's text is never markup.
func TestToastEscapesItsText(t *testing.T) {
	t.Parallel()
	html := renderHTML(t, components.Toast(components.ToastProps{ID: "toast-1", Text: `<b>hola</b> "x"`}))

	assert.Contains(t, html, "&lt;b&gt;hola&lt;/b&gt;")
	assert.NotContains(t, html, "<b>hola</b>")
}
