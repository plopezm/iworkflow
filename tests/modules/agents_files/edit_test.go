package agents_files_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/agents_files/domain/limits"
	"iworkflow/internal/modules/agents_files/domain/models"
)

const (
	// unsavedText is the Spanish label the toolbar shows while the draft differs from the file on disk.
	unsavedText = "Cambios sin guardar"
	// editorMarker starts every draft of these tests, so the textarea can be found in the response.
	editorMarker = "# marca"
	// notFoundText is the Spanish text of a missing AGENTS.md, with its prefix.
	notFoundText = "fichero AGENTS.md no encontrado: "
	// malformedText is the Spanish text of an identifier that is not a UUID, with its prefix.
	malformedText = "identificador de fichero AGENTS.md inválido: nope"
)

// editLinkText matches the text of the Edit link, whatever whitespace the template puts around it.
var editLinkText = regexp.MustCompile(`>\s*Editar\s*</a>`)

// postContent posts the draft to the content endpoint of a file as the editor form does.
func (s *server) postContent(path string, content string) *httptest.ResponseRecorder {
	s.t.Helper()
	form := url.Values{"content": {content}}.Encode()
	return s.send(http.MethodPost, path, strings.NewReader(form), "application/x-www-form-urlencoded")
}

// postState posts the draft to the state endpoint of a file as the editor form does on each change.
func (s *server) postState(path string, content string) *httptest.ResponseRecorder {
	s.t.Helper()
	form := url.Values{"content": {content}}.Encode()
	return s.send(http.MethodPost, path, strings.NewReader(form), "application/x-www-form-urlencoded")
}

// readOnDisk returns the content the use case reads from disk for a stored file.
func (s *server) readOnDisk(id string) string {
	s.t.Helper()
	parsed, err := models.ParseAgentsFileID(id)
	require.NoError(s.t, err)
	stored, err := s.module.Read.Execute(context.Background(), parsed)
	require.NoError(s.t, err)
	return stored.Content
}

func TestEditorGetShowsTheContentOnDisk(t *testing.T) {
	s := newServer(t)
	file := s.storedFile("Editor demo")
	path := "/agents-files/" + file.ID.String() + "/content"

	recorder := s.send(http.MethodGet, path, nil, "")

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), `hx-post="`+path+`"`)
	require.Contains(t, recorder.Body.String(), "# Editor demo")
	require.NotContains(t, recorder.Body.String(), unsavedText)
}

func TestEditorSaveWritesTheFileAndRendersTheDiskContent(t *testing.T) {
	s := newServer(t)
	file := s.storedFile("Guardar demo")
	path := "/agents-files/" + file.ID.String() + "/content"

	recorder := s.postContent(path, "# nuevo\r\nlinea\n")

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "# nuevo\nlinea\n", s.readOnDisk(file.ID.String()), "CRLF is stored as LF")
	require.Contains(t, recorder.Body.String(), "# nuevo")
	require.NotContains(t, recorder.Body.String(), unsavedText)
	require.NotContains(t, recorder.Body.String(), "error running server function")
}

func TestEditorRejectsInvalidContentAndKeepsTheDraft(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		wantError string
	}{
		{name: "empty", content: "", wantError: "error running server function: el fichero está vacío"},
		{
			name:      "not UTF-8",
			content:   editorMarker + "\xff",
			wantError: "error running server function: el fichero no es texto UTF-8 válido",
		},
		{
			name:      "too large",
			content:   editorMarker + strings.Repeat("a", limits.MaxContentBytes),
			wantError: "error running server function: el fichero supera el tamaño máximo de 512 KiB",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newServer(t)
			file := s.storedFile("Rechazo " + tc.name)
			original := s.readOnDisk(file.ID.String())
			path := "/agents-files/" + file.ID.String() + "/content"

			recorder := s.postContent(path, tc.content)

			require.Equal(t, http.StatusBadRequest, recorder.Code)
			require.Contains(t, recorder.Body.String(), tc.wantError)
			require.Equal(t, original, s.readOnDisk(file.ID.String()), "a rejected save must not touch the file")
			if tc.content != "" {
				require.Contains(t, recorder.Body.String(), editorMarker, "the editor keeps the draft")
			}
			require.Contains(t, recorder.Body.String(), unsavedText, "the draft still differs from the file")
		})
	}
}

func TestEditorUnknownIDIsA404OnEveryEndpoint(t *testing.T) {
	s := newServer(t)
	id, err := models.NewAgentsFileID()
	require.NoError(t, err)
	base := "/agents-files/" + id.String() + "/content"

	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{name: "GET editor", method: http.MethodGet, path: base, wantStatus: http.StatusNotFound},
		{name: "POST save", method: http.MethodPost, path: base, wantStatus: http.StatusNotFound},
		{name: "POST state", method: http.MethodPost, path: base + "/state", wantStatus: http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := s.send(tc.method, tc.path, strings.NewReader("content=%23+x"), "application/x-www-form-urlencoded")

			require.Equal(t, tc.wantStatus, recorder.Code)
			if tc.wantStatus == http.StatusNotFound {
				require.Contains(t, recorder.Body.String(), notFoundText+id.String())
			} else {
				require.Empty(t, recorder.Body.String())
			}
		})
	}
}

func TestEditorMalformedIDIsA400OnTheFragmentEndpoints(t *testing.T) {
	s := newServer(t)

	get := s.send(http.MethodGet, "/agents-files/nope/content", nil, "")
	post := s.postContent("/agents-files/nope/content", "# x")
	state := s.postState("/agents-files/nope/content/state", "# x")

	require.Equal(t, http.StatusBadRequest, get.Code)
	require.Contains(t, get.Body.String(), malformedText)
	require.Equal(t, http.StatusBadRequest, post.Code)
	require.Contains(t, post.Body.String(), malformedText)
	require.Equal(t, http.StatusNoContent, state.Code, "the state endpoint never shows an error")
	require.Empty(t, state.Body.String())
}

func TestEditorStateAnswersOutOfBandAndLabelsTheDraftOnlyWhenItDiffers(t *testing.T) {
	cases := []struct {
		name      string
		draft     string
		wantLabel bool
	}{
		{name: "draft equals the file", draft: "# State demo\n", wantLabel: false},
		{name: "draft differs from the file", draft: "# State demo\nmás\n", wantLabel: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newServer(t)
			file := s.storedFile("State demo")
			original := s.readOnDisk(file.ID.String())

			recorder := s.postState("/agents-files/"+file.ID.String()+"/content/state", tc.draft)

			require.Equal(t, http.StatusOK, recorder.Code)
			require.Contains(t, recorder.Body.String(), `hx-swap-oob="true"`)
			require.Contains(t, recorder.Body.String(), `id="agents-edit-`+file.ID.String()+`-toolbar"`)
			if tc.wantLabel {
				require.Contains(t, recorder.Body.String(), unsavedText)
			} else {
				require.NotContains(t, recorder.Body.String(), unsavedText)
			}
			require.Equal(t, original, s.readOnDisk(file.ID.String()), "the state endpoint never writes")
		})
	}
}

func TestEditTabIsRegisteredAndRendersTheEditor(t *testing.T) {
	s := newServer(t)
	file := s.storedFile("Pestaña editar")
	registry, err := dock.NewRegistry(s.module.Tabs()...)
	require.NoError(t, err)
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})
	path := "/agents-files/" + file.ID.String() + "/edit"

	var page strings.Builder
	require.NoError(t, registry.Render(ctx, path).Render(ctx, &page))

	require.Equal(t, "Pestaña editar", registry.Title(ctx, path))
	require.Equal(t, "§", registry.Icon(path))
	require.Contains(t, page.String(), `title="Pestaña editar">Pestaña editar</h1>`)
	require.Contains(t, page.String(), `hx-post="/agents-files/`+file.ID.String()+`/content"`)
	require.Contains(t, page.String(), "# Pestaña editar")
}

func TestEditTabOfAnUnknownFileFallsBackToTheAgentsMDTitle(t *testing.T) {
	s := newServer(t)
	id, err := models.NewAgentsFileID()
	require.NoError(t, err)
	registry, err := dock.NewRegistry(s.module.Tabs()...)
	require.NoError(t, err)
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})
	path := "/agents-files/" + id.String() + "/edit"

	var page strings.Builder
	require.NoError(t, registry.Render(ctx, path).Render(ctx, &page))

	require.Equal(t, "AGENTS.md", registry.Title(ctx, path))
	require.Contains(t, page.String(), notFoundText+id.String())
	require.NotContains(t, page.String(), `name="content"`, "an unreadable file shows no editor")
}

func TestCardHasAnEditLinkToTheEditTab(t *testing.T) {
	s := newServer(t)
	id := s.storedFile("Con enlace").ID.String()

	recorder := s.send(http.MethodGet, "/agents-files/"+id+"/card", nil, "")

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), `data-dock-path="/agents-files/`+id+`/edit"`)
	require.Regexp(t, editLinkText, recorder.Body.String())
}
