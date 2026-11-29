package components_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/components"
)

func editorProps(path string, draft string, dirty bool) components.FileEditorProps {
	return components.FileEditorProps{
		ID: "ed", ToolbarID: "ed-bar", GutterID: "ed-gutter",
		SaveURL: "/save", StateURL: "/state", ReloadURL: "/reload",
		Hidden: []components.HiddenField{{Name: "id", Value: "42"}},
		Path:   path, Name: path, Draft: draft, Dirty: dirty,
	}
}

func TestFileEditorPostsToItsURLsAndCarriesItsHiddenFields(t *testing.T) {
	html := renderHTML(t, components.FileEditor(editorProps("a.go", "x\n", false)))

	require.Contains(t, html, `hx-post="/save"`)
	require.Contains(t, html, `hx-post="/state"`)
	require.Contains(t, html, `hx-get="/reload"`)
	require.Contains(t, html, `<input type="hidden" name="id" value="42">`)
	require.Contains(t, html, `name="content"`)
	require.Contains(t, html, `id="ed-gutter"`)
	require.NotContains(t, html, "data-md-form", "only Markdown files get the switch")
}

func TestFileEditorOffersTheMarkdownSwitchAndSavesOnlyWhenDirty(t *testing.T) {
	clean := renderHTML(t, components.FileEditor(editorProps("AGENTS.md", "# t\n", false)))
	require.Contains(t, clean, `data-md-form="/markdown/preview"`)
	require.Contains(t, clean, "disabled")

	dirty := renderHTML(t, components.FileEditorToolbar(editorProps("AGENTS.md", "# u\n", true), false))
	require.Contains(t, dirty, "Unsaved changes")
	require.NotContains(t, dirty, "disabled")
}

func TestFileEditorStateUpdateIsOutOfBand(t *testing.T) {
	html := renderHTML(t, components.FileEditorStateUpdate(editorProps("a.go", "x\n", true)))

	require.Contains(t, html, `hx-swap-oob="true"`)
	require.Contains(t, html, `hx-swap-oob="innerHTML:#ed-gutter"`)
}
