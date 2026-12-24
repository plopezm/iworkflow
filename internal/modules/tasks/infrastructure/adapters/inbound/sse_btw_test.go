package inbound_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/notify"
	"iworkflow/internal/modules/tasks/domain/models"
	httpinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/events"
)

// A btw question stored or ended reaches the open pages as a "btw-questions" event whose data is the task: the lists of
// the other tabs refresh on it. It is not an "activity" notice, which would make the main transcript refetch.
func TestBoardStreamAnnouncesABtwQuestionAsItsOwnEventWithoutActivity(t *testing.T) {
	t.Parallel()
	bus := events.NewEventBus(events.DefaultCapacity)
	streams := httpinbound.NewTaskStreams(bus).WithNotices(notify.NewHub())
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

	id, err := models.NewTaskID()
	require.NoError(t, err)
	bus.Publish(models.EphemeralTaskEvent(id, models.BtwQuestionsChangedEventKind{}, time.Now()))

	event := readSSEEvent(t, reader)
	assert.Equal(t, "btw-questions", event.name)
	assert.Equal(t, id.String(), event.data)
}
