package irelay

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

func silentLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// nextHubEvent reads one event of a subscription, failing the test if none comes in time.
func nextHubEvent(t *testing.T, events <-chan relayproto.Event) relayproto.Event {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(5 * time.Second):
		require.FailNow(t, "no event was published")
		return relayproto.Event{}
	}
}

// noHubEvent asserts that nothing was published to the subscription.
func noHubEvent(t *testing.T, events <-chan relayproto.Event) {
	t.Helper()
	select {
	case event := <-events:
		require.FailNow(t, "an event was published too early", "%+v", event)
	default:
	}
}

// The events file of a task is named after its worktree, so the node can tell the task of each line it reads.
func TestEventsFileNameRoundTripsTheWorktreeFolder(t *testing.T) {
	rel, ok := decodeEventsFileName(EventsFileName("ws/task-1"))
	assert.True(t, ok)
	assert.Equal(t, "ws/task-1", rel)

	_, ok = decodeEventsFileName("notes.jsonl")
	assert.False(t, ok, "a name that is not a worktree folder is not a task's events file")
}

// Each complete line of a task's events file is published once, as a hook of that task, in the order it was written.
func TestAgentEventsPublishEachCompleteLineOfATaskFile(t *testing.T) {
	dir := t.TempDir()
	hub := NewEventHub(silentLogger())
	events, cancel := hub.Subscribe()
	defer cancel()
	producer := NewAgentEventProducer(dir, hub, silentLogger())
	file := filepath.Join(dir, EventsFileName("ws/task-1"))
	require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_start"}`+"\n"+`{"type":"agent_settled"}`+"\n"), 0o600))

	require.NoError(t, producer.Scan())

	first := nextHubEvent(t, events)
	second := nextHubEvent(t, events)
	assert.Equal(t, "hook", first.Kind)
	assert.Equal(t, "ws/task-1", first.Task)
	assert.JSONEq(t, `{"type":"agent_start"}`, string(first.Payload))
	assert.JSONEq(t, `{"type":"agent_settled"}`, string(second.Payload))
	assert.Less(t, first.Seq, second.Seq)
}

// A line the hook is still writing is not published until its newline arrives, so a master never reads half a line.
func TestAgentEventsWaitForTheRestOfALine(t *testing.T) {
	dir := t.TempDir()
	hub := NewEventHub(silentLogger())
	events, cancel := hub.Subscribe()
	defer cancel()
	producer := NewAgentEventProducer(dir, hub, silentLogger())
	file := filepath.Join(dir, EventsFileName("ws/task-1"))
	require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_`), 0o600))

	require.NoError(t, producer.Scan())
	noHubEvent(t, events)

	appendTo(t, file, `start"}`+"\n")
	require.NoError(t, producer.Scan())
	assert.JSONEq(t, `{"type":"agent_start"}`, string(nextHubEvent(t, events).Payload))
}

// A line that is not JSON, and a file that is not a task's events file, are skipped: the file is written by a program the
// node does not control, so neither stops the producer.
func TestAgentEventsSkipsWhatIsNotAnEventOfATask(t *testing.T) {
	dir := t.TempDir()
	hub := NewEventHub(silentLogger())
	events, cancel := hub.Subscribe()
	defer cancel()
	producer := NewAgentEventProducer(dir, hub, silentLogger())
	require.NoError(t, os.WriteFile(filepath.Join(dir, EventsFileName("ws/task-1")), []byte("not json\n"+`{"type":"agent_start"}`+"\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte(`{"type":"agent_start"}`+"\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "zz.jsonl"), []byte(`{"type":"agent_start"}`+"\n"), 0o600))

	require.NoError(t, producer.Scan())

	event := nextHubEvent(t, events)
	assert.Equal(t, "ws/task-1", event.Task)
	assert.JSONEq(t, `{"type":"agent_start"}`, string(event.Payload))
	noHubEvent(t, events)
}

// A file that was rewritten shorter is read again from its start, not from the offset of the old one.
func TestAgentEventsReadsARewrittenFileFromItsStart(t *testing.T) {
	dir := t.TempDir()
	hub := NewEventHub(silentLogger())
	events, cancel := hub.Subscribe()
	defer cancel()
	producer := NewAgentEventProducer(dir, hub, silentLogger())
	file := filepath.Join(dir, EventsFileName("ws/task-1"))
	require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_start"}`+"\n"+`{"type":"agent_settled"}`+"\n"), 0o600))
	require.NoError(t, producer.Scan())
	nextHubEvent(t, events)
	nextHubEvent(t, events)

	require.NoError(t, os.WriteFile(file, []byte(`{"type":"notice"}`+"\n"), 0o600))
	require.NoError(t, producer.Scan())

	assert.JSONEq(t, `{"type":"notice"}`, string(nextHubEvent(t, events).Payload))
}

// The producer runs until its context ends, then returns.
func TestAgentEventsRunStopsWithItsContext(t *testing.T) {
	producer := NewAgentEventProducer(t.TempDir(), NewEventHub(silentLogger()), silentLogger())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- producer.Run(ctx, time.Millisecond) }()

	cancel()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		require.FailNow(t, "the producer did not stop with its context")
	}
}

// appendTo adds text to the end of file, as the hook command does.
func appendTo(t *testing.T, file string, text string) {
	t.Helper()
	handle, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = handle.WriteString(text)
	require.NoError(t, err)
	require.NoError(t, handle.Close())
}

// A producer that starts over files that already hold events publishes only the lines written after it started: the
// lines of an earlier run are not replayed as new events.
func TestAgentEventsRestartDoesNotReplayTheLinesOfAnEarlierRun(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, EventsFileName("ws/task-1"))
	require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_start"}`+"\n"), 0o600))
	hub := NewEventHub(silentLogger())
	events, cancel := hub.Subscribe()
	defer cancel()

	restarted := NewAgentEventProducer(dir, hub, silentLogger())
	require.NoError(t, restarted.Scan())
	noHubEvent(t, events)

	appendTo(t, file, `{"type":"agent_settled"}`+"\n")
	require.NoError(t, restarted.Scan())
	assert.JSONEq(t, `{"type":"agent_settled"}`, string(nextHubEvent(t, events).Payload))
	noHubEvent(t, events)
}

// A file created after the producer started is read from its first line, as a launch that begins later writes it.
func TestAgentEventsReadsAFileThatAppearsAfterTheStart(t *testing.T) {
	dir := t.TempDir()
	hub := NewEventHub(silentLogger())
	events, cancel := hub.Subscribe()
	defer cancel()
	producer := NewAgentEventProducer(dir, hub, silentLogger())
	require.NoError(t, os.WriteFile(filepath.Join(dir, EventsFileName("ws/task-2")), []byte(`{"type":"agent_start"}`+"\n"), 0o600))

	require.NoError(t, producer.Scan())

	assert.JSONEq(t, `{"type":"agent_start"}`, string(nextHubEvent(t, events).Payload))
}

// A file replaced by another one of the same size, or a larger one, is read from its start: a size check alone misses it.
func TestAgentEventsDetectsAReplacedFileOfEqualOrLargerSize(t *testing.T) {
	cases := map[string]string{
		"equal size":  "agent_begin",
		"larger size": "agent_started_now",
	}
	for name, typ := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, EventsFileName("ws/task-1"))
			require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_start"}`+"\n"), 0o600))
			hub := NewEventHub(silentLogger())
			events, cancel := hub.Subscribe()
			defer cancel()
			producer := NewAgentEventProducer(dir, hub, silentLogger())
			require.NoError(t, producer.Scan())
			noHubEvent(t, events)

			replacement := filepath.Join(dir, "replacement.tmp")
			require.NoError(t, os.WriteFile(replacement, []byte(`{"type":"`+typ+`"}`+"\n"), 0o600))
			require.NoError(t, os.Rename(replacement, file))
			require.NoError(t, producer.Scan())

			assert.JSONEq(t, `{"type":"`+typ+`"}`, string(nextHubEvent(t, events).Payload))
		})
	}
}

// A file rewritten in place with the same size, as a truncate and a write do, is read from its start too.
func TestAgentEventsDetectsAnInPlaceRewriteOfTheSameSize(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, EventsFileName("ws/task-1"))
	require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_start"}`+"\n"), 0o600))
	hub := NewEventHub(silentLogger())
	events, cancel := hub.Subscribe()
	defer cancel()
	producer := NewAgentEventProducer(dir, hub, silentLogger())
	require.NoError(t, producer.Scan())
	noHubEvent(t, events)

	require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_begin"}`+"\n"), 0o600))
	require.NoError(t, producer.Scan())

	assert.JSONEq(t, `{"type":"agent_begin"}`, string(nextHubEvent(t, events).Payload))
}

// A file that stays unreadable is reported once per interval, not on every scan: the scan runs every 250 ms.
func TestAgentEventsWarnsOncePerFileWhileItStaysUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode, so the file cannot stay unreadable")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, EventsFileName("ws/task-1"))
	require.NoError(t, os.WriteFile(file, []byte(`{"type":"agent_start"}`+"\n"), 0o600))
	require.NoError(t, os.Chmod(file, 0o000))
	t.Cleanup(func() { _ = os.Chmod(file, 0o600) }) //nolint:errcheck // restores the mode so the folder can be removed
	var logs bytes.Buffer
	producer := NewAgentEventProducer(dir, NewEventHub(silentLogger()), slog.New(slog.NewTextHandler(&logs, nil)))

	for range 40 {
		require.NoError(t, producer.Scan())
	}

	assert.Equal(t, 1, strings.Count(logs.String(), "cannot read an agent events file"), logs.String())
}

// An events file that has not changed for longer than the retention is removed, so the folder does not grow with every
// task ever run, and it is not read.
func TestAgentEventsPrunesTheFilesOfTasksThatEndedLongAgo(t *testing.T) {
	dir := t.TempDir()
	hub := NewEventHub(silentLogger())
	events, cancel := hub.Subscribe()
	defer cancel()
	producer := NewAgentEventProducer(dir, hub, silentLogger())
	old := filepath.Join(dir, EventsFileName("ws/old"))
	recent := filepath.Join(dir, EventsFileName("ws/recent"))
	require.NoError(t, os.WriteFile(old, []byte(`{"type":"agent_start"}`+"\n"), 0o600))
	require.NoError(t, os.WriteFile(recent, []byte(`{"type":"agent_start"}`+"\n"), 0o600))
	longAgo := time.Now().Add(-(8 * 24 * time.Hour))
	require.NoError(t, os.Chtimes(old, longAgo, longAgo))

	require.NoError(t, producer.Scan())

	_, err := os.Stat(old)
	assert.ErrorIs(t, err, fs.ErrNotExist, "the events file of a task that ended long ago is pruned")
	_, err = os.Stat(recent)
	assert.NoError(t, err, "a recent events file is kept")
	event := nextHubEvent(t, events)
	assert.Equal(t, "ws/recent", event.Task)
	noHubEvent(t, events)
}
