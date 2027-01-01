package components_test

import (
	"encoding/json"
	html2 "html"
	"regexp"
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

func TestFileEditorMountsTheCodeMirrorEditorOverAHiddenField(t *testing.T) {
	html := renderHTML(t, components.FileEditor(editorProps("a.go", "x := 1\n", false)))

	require.Contains(t, html, `data-code-mount`, "CodeMirror is mounted here by web/static/js/code.js")
	require.Contains(t, html, `<textarea`)
	require.Contains(t, html, `name="content"`)
	require.Contains(t, html, `data-code-editor`)
	require.Contains(t, html, `data-code-filename="a.go"`, "the language is picked from the file name")
	require.Contains(t, html, "hidden", "the textarea is the form field only; the editor shows the text")
	require.Contains(t, html, `id="ed-gutter"`, "the server-rendered line marks stay")
	require.NotContains(t, html, "code-layer", "the highlight.js layer is gone")
	require.NotContains(t, html, "code-input", "the transparent textarea is gone")
}

// navigationLabelKeys are the labels the navigation script reads from data-code-nav-labels (web/static/js/code_navigation.js).
var navigationLabelKeys = []string{
	"definition", "references", "back", "forward", "loading", "noWord", "noDefinition", "noReferences", "noImport",
	"failed", "network", "truncated", "close", "titleDefinitions", "titleReferences", "titleImport", "titleMenu",
}

func TestFileEditorNavigationOffersItsButtonsWhenAskedFor(t *testing.T) {
	props := editorProps("a.go", "x\n", false)
	props.Navigate = true

	html := renderHTML(t, components.FileEditor(props))

	for _, action := range []string{"back", "forward", "definition", "references"} {
		require.Contains(t, html, `data-code-nav-action="`+action+`"`)
	}
	require.Contains(t, html, `data-code-nav-action="back" disabled`, "there is nothing to go back to when the editor opens")
	require.Contains(t, html, "Go to definition")
	require.Contains(t, html, "Find references")
}

func TestFileEditorWithoutNavigationHasNoNavigationButtons(t *testing.T) {
	html := renderHTML(t, components.FileEditor(editorProps("a.go", "x\n", false)))

	require.NotContains(t, html, "data-code-nav-action")
}

func TestFileEditorCarriesTheNavigationLabelsAsJSON(t *testing.T) {
	html := renderHTML(t, components.FileEditor(editorProps("a.go", "x\n", false)))

	match := regexp.MustCompile(`data-code-nav-labels="([^"]*)"`).FindStringSubmatch(html)
	require.Len(t, match, 2, "the code box names its labels")
	var labels map[string]string
	require.NoError(t, json.Unmarshal([]byte(html2.UnescapeString(match[1])), &labels))
	for _, key := range navigationLabelKeys {
		require.NotEmpty(t, labels[key], "label %q", key)
	}
	require.Contains(t, labels["noDefinition"], "{name}", "the script fills the name in")
	require.Contains(t, labels["titleReferences"], "{count}")
}
