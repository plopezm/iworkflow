package inbound_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/notify"
	httpinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/events"
)

// sseEvent is one event read from a stream: its name and the data lines joined with newlines, as a browser sees it.
type sseEvent struct {
	name string
	data string
}

// readSSEEvent reads the next event of the stream.
func readSSEEvent(t *testing.T, reader *bufio.Reader) sseEvent {
	t.Helper()
	var event sseEvent
	var data []string
	for {
		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		line = strings.TrimSuffix(line, "\n")
		switch {
		case line == "":
			event.data = strings.Join(data, "\n")
			return event
		case strings.HasPrefix(line, "event: "):
			event.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = append(data, strings.TrimPrefix(line, "data: "))
		}
	}
}

// The page stream writes a "toast" event per toast of the hub, whose data is the rendered, escaped toast the page
// appends to its toast stack.
func TestBoardStreamWritesTheToastEventWithTheEscapedToast(t *testing.T) {
	t.Parallel()
	hub := notify.NewHub()
	streams := httpinbound.NewTaskStreams(events.NewEventBus(events.DefaultCapacity)).WithNotices(hub)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		streams.BoardEvents(w, r.WithContext(i18n.WithState(r.Context(), i18n.State{Locale: i18n.En, Chosen: true})))
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	require.NoError(t, err)
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	reader := bufio.NewReader(response.Body)
	require.Equal(t, "reset", readSSEEvent(t, reader).name, "the subscription exists once the stream starts")

	hub.ShowToast(`Arregla el login: <img src=x onerror="alert(1)"> & más`)

	event := readSSEEvent(t, reader)
	assert.Equal(t, "toast", event.name)
	assert.Contains(t, event.data, `id="toast-1"`)
	assert.Contains(t, event.data, `data-toast`)
	assert.Contains(t, event.data, "Arregla el login: &lt;img src=x onerror=&#34;alert(1)&#34;&gt; &amp; más",
		"the untrusted text is escaped in the markup")
	assert.NotContains(t, event.data, "<img", "no raw markup from the agent reaches the page")
}
