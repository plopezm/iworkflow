package app_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
)

// postFileForm posts a multipart form with one file in the "images" field, the way the task form sends its files, through
// the composed router. The request is in Spanish.
func postFileForm(t *testing.T, handler http.Handler, target string, fields map[string]string, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for field, value := range fields {
		require.NoError(t, writer.WriteField(field, value))
	}
	part, err := writer.CreateFormFile("images", name)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	request := httptest.NewRequest(http.MethodPost, target, &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.AddCookie(&http.Cookie{Name: i18n.LocaleCookie, Value: "es"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	return rec
}

// A 3 MiB PDF fits the bound of the task form: the create and edit routes read it, so the form is not refused by the
// body limit of the server. The workspace and the task of these requests do not exist; the answer is about them, not about
// the size, which is what the test checks.
func TestTaskFormRoutesReadAFileOf3MiBThroughTheComposedServer(t *testing.T) {
	t.Parallel()
	router := newRouter(t)
	pdf := append([]byte("%PDF-1.4\n"), make([]byte, 3<<20)...)
	tests := map[string]struct {
		target string
		fields map[string]string
	}{
		"create": {target: "/board/tasks", fields: map[string]string{"workspace_id": uuid.NewString(), "prompt": "p"}},
		"edit":   {target: "/tasks/" + uuid.NewString() + "/update", fields: map[string]string{"title": "t", "prompt": "p"}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rec := postFileForm(t, router, test.target, test.fields, "manual.pdf", pdf)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.NotContains(t, rec.Body.String(), "tamaño máximo", "the body limit of the server refused the form")
			assert.NotContains(t, rec.Body.String(), "4 MiB", "the file is within the limit of one file")
		})
	}
}

// A file over the limit of one file is refused by name, with the file wording: the body is read, the file is not.
func TestTaskCreateRefusesAFileOver4MiBByName(t *testing.T) {
	t.Parallel()
	router := newRouter(t)
	big := append([]byte("%PDF-1.4\n"), make([]byte, 4<<20)...)

	rec := postFileForm(t, router, "/board/tasks", map[string]string{"workspace_id": uuid.NewString(), "prompt": "p"}, "grande.pdf", big)

	assert.Contains(t, rec.Body.String(), "grande.pdf: el archivo supera los 4 MiB")
}

// The composer's message route keeps the default body limit of the server: a message is refused over 2 MiB with its own
// wording, as before. Only the task form routes take the larger bound.
func TestComposerMessageRouteKeepsTheDefaultBodyLimit(t *testing.T) {
	t.Parallel()
	router := newRouter(t)
	image := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 3<<20)...)

	rec := postFileForm(t, router, "/tasks/"+uuid.NewString()+"/messages", map[string]string{"message": "hola", "mode": "steer"}, "foto.png", image)

	assert.Contains(t, rec.Body.String(), "las imágenes superan el tamaño máximo del formulario")
}
