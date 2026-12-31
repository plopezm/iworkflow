package app_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The part of an upload that does not fit in memory is written to the temporary folder. No route that reads a task form
// may leave it there, whether the form is accepted or refused. It runs on a real server, which removes on its own only
// the files of the request it received, not those of a copy made by a middleware.
func TestTaskFormRoutesLeaveNoUploadInTheTemporaryFolder(t *testing.T) {
	router := newRouter(t)
	taskID := uuid.NewString()
	tests := map[string]struct {
		target string
		fields map[string]string
		size   int
	}{
		"create":           {target: "/board/tasks", fields: map[string]string{"workspace_id": uuid.NewString(), "prompt": "p"}, size: 3 << 20},
		"edit":             {target: "/tasks/" + taskID + "/update", fields: map[string]string{"title": "t", "prompt": "p"}, size: 3 << 20},
		"file over 4 MiB":  {target: "/board/tasks", fields: map[string]string{"prompt": "p"}, size: 5 << 20},
		"composer message": {target: "/tasks/" + taskID + "/messages", fields: map[string]string{"message": "hola", "mode": "steer"}, size: 3 << 19},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			t.Setenv("TMPDIR", folder)
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for field, value := range test.fields {
				require.NoError(t, writer.WriteField(field, value))
			}
			part, err := writer.CreateFormFile("images", "manual.pdf")
			require.NoError(t, err)
			_, err = part.Write(append([]byte("%PDF-1.4\n"), make([]byte, test.size)...))
			require.NoError(t, err)
			require.NoError(t, writer.Close())
			server := httptest.NewServer(router)

			response, err := http.Post(server.URL+test.target, writer.FormDataContentType(), &body)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			server.Close() // waits for the handler and for the cleanup of the server

			left, err := os.ReadDir(folder)
			require.NoError(t, err)
			assert.Empty(t, left)
		})
	}
}
