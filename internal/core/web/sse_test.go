package web_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/web"
)

func TestSSESendWritesOneDataLinePerLineOfTheData(t *testing.T) {
	t.Parallel()
	recorder := httptest.NewRecorder()
	stream, ok := web.NewSSE(recorder)
	require.True(t, ok)

	require.NoError(t, stream.Send(context.Background(), "", "toast", "<div>\nuno\r\ndos</div>"))

	require.Equal(t, "event: toast\ndata: <div>\ndata: uno\ndata: dos</div>\n\n", recorder.Body.String(),
		"a newline in the data must not end the event early: every line gets its own data field")
}

func TestSSESendKeepsSingleLineDataUnchanged(t *testing.T) {
	t.Parallel()
	recorder := httptest.NewRecorder()
	stream, ok := web.NewSSE(recorder)
	require.True(t, ok)

	require.NoError(t, stream.Send(context.Background(), "7", "changed", "task-1"))

	require.Equal(t, "id: 7\nevent: changed\ndata: task-1\n\n", recorder.Body.String())
}
