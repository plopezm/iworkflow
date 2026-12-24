package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/modules/tasks/domain/models"
)

func TestDecodeLineMapsThePiLifecycleToDomainEvents(t *testing.T) {
	cases := []struct {
		name string
		line string
		want models.AgentEvent
		ok   bool
	}{
		{"start", `{"type":"agent_start"}`, models.RunStarted{}, true},
		{"settled", `{"type":"agent_settled"}`, models.RunSettled{}, true},
		{"select dialog", `{"type":"dialog_start","id":"ui-1","kind":"select","title":"Pick"}`,
			models.DialogRequested{Request: models.DialogRequest{ID: "ui-1", Title: "Pick", Kind: models.SelectDialog{}}}, true},
		{"confirm dialog", `{"type":"dialog_start","id":"ui-2","kind":"confirm","title":"Sure?"}`,
			models.DialogRequested{Request: models.DialogRequest{ID: "ui-2", Title: "Sure?", Kind: models.ConfirmDialog{}}}, true},
		{"custom dialog is an input", `{"type":"dialog_start","id":"ui-3","kind":"custom","title":""}`,
			models.DialogRequested{Request: models.DialogRequest{ID: "ui-3", Kind: models.InputDialog{}}}, true},
		{"dialog end", `{"type":"dialog_end","id":"ui-1"}`, models.DialogResolved{DialogID: "ui-1"}, true},
		{"background work", `{"type":"activity","active":2}`, models.SubagentsChanged{Active: 2}, true},
		{"no background work", `{"type":"activity","active":0}`, models.SubagentsChanged{}, true},
		{"notice", `{"type":"notice","kind":"warning","title":"Heads up"}`, models.Notice{Level: models.NoticeWarning, Message: "Heads up"}, true},
		{"notice of unknown level is info", `{"type":"notice","kind":"x","title":"Hi"}`, models.Notice{Level: models.NoticeInfo, Message: "Hi"}, true},
		{"notice without text", `{"type":"notice","kind":"info"}`, nil, false},
		{"dialog without id", `{"type":"dialog_start","kind":"select"}`, nil, false},
		{"unknown type", `{"type":"other"}`, nil, false},
		{"not json", `garbage`, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decodeLine([]byte(tc.line))
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString(text)
	require.NoError(t, err)
	require.NoError(t, file.Close())
}

func (s *recordingSink) all() []models.AgentEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]models.AgentEvent(nil), s.events...)
}

func TestPrepareCreatesAPrivateFolderPerTask(t *testing.T) {
	task := newTask(t)
	launch, events, err := sideChannel{dir: t.TempDir()}.prepare(task, installPiExtension)
	require.NoError(t, err)
	extension := launch.args[1]
	folder := filepath.Dir(extension)
	assert.Equal(t, folder, filepath.Dir(events))
	info, err := os.Stat(folder)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	body, err := os.ReadFile(extension)
	require.NoError(t, err)
	assert.Contains(t, string(body), "agent_settled")
}

func TestTailDeliversCompleteLinesAndWaitsForTheRestOfAPartialOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	appendTo(t, path, "")
	sink := &recordingSink{}
	tail := startTail(path, func(event models.AgentEvent) { sink.Handle(t.Context(), models.TaskID{}, event) })

	appendTo(t, path, `{"type":"agent_start"}`+"\n"+`{"type":"agent_set`)
	require.Eventually(t, func() bool { return len(sink.all()) == 1 }, 2*time.Second, 20*time.Millisecond)
	appendTo(t, path, `tled"}`+"\n")
	require.Eventually(t, func() bool { return len(sink.all()) == 2 }, 2*time.Second, 20*time.Millisecond)
	tail.stop()
	tail.stop()

	assert.Equal(t, []models.AgentEvent{models.RunStarted{}, models.RunSettled{}}, sink.all())
}

func TestTailStopReadsWhatWasWrittenBeforeIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	appendTo(t, path, "")
	sink := &recordingSink{}
	tail := startTail(path, func(event models.AgentEvent) { sink.Handle(t.Context(), models.TaskID{}, event) })
	appendTo(t, path, `{"type":"agent_settled"}`+"\n")
	tail.stop()
	assert.Equal(t, []models.AgentEvent{models.RunSettled{}}, sink.all())
}

func TestTheLaunchLoadsTheExtensionAndTheProgramEventsReachTheSink(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term).WithSideChannel(t.TempDir())
	task := newTask(t)
	sink := &recordingSink{}
	require.NoError(t, runtime.Start(t.Context(), task, "/work", true, models.LaunchOptions{}, sink))

	spawns := term.spawned()
	require.Len(t, spawns, 1)
	assert.Equal(t, extensionFlag, spawns[0].argv[2])
	var channel string
	for _, entry := range spawns[0].env {
		if entry.Key == sideChannelEnv {
			channel = entry.Value
		}
	}
	require.NotEmpty(t, channel)
	assert.FileExists(t, spawns[0].argv[3])

	appendTo(t, channel, `{"type":"agent_start"}`+"\n")
	require.Eventually(t, func() bool { return len(sink.all()) == 1 }, 2*time.Second, 20*time.Millisecond)
	appendTo(t, channel, `{"type":"agent_settled"}`+"\n")
	term.exit(task, int32Ptr(0))

	// What the program wrote before it ended arrives before its exit.
	events := sink.all()
	require.Len(t, events, 3)
	assert.Equal(t, models.RunStarted{}, events[0])
	assert.Equal(t, models.RunSettled{}, events[1])
	assert.Equal(t, models.ProcessExited{Code: int32Ptr(0)}, events[2])
}

func TestStopEndsTheTailAndDeliversOneExit(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term).WithSideChannel(t.TempDir())
	task := newTask(t)
	sink := &recordingSink{}
	require.NoError(t, runtime.Start(t.Context(), task, "/work", true, models.LaunchOptions{}, sink))
	require.NoError(t, runtime.Stop(t.Context(), task))
	assert.Len(t, sink.exits(), 1)
}

func TestWithoutASideChannelTheLaunchIsUnchanged(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term)
	require.NoError(t, runtime.Start(t.Context(), newTask(t), "/work", true, models.LaunchOptions{}, &recordingSink{}))
	assert.Equal(t, []string{testProgram, "--continue"}, term.spawned()[0].argv)
}

func TestAProgramEndingWhileSpawnReturnsLeavesNoTailBehind(t *testing.T) {
	term := newFakeTerminal()
	runtime := newTestRuntime(term).WithSideChannel(t.TempDir())
	task := newTask(t)
	term.onSpawn = func() { term.exit(task, int32Ptr(1)) }
	sink := &recordingSink{}
	require.NoError(t, runtime.Start(t.Context(), task, "/work", true, models.LaunchOptions{}, sink))
	require.Len(t, sink.exits(), 1)

	var channel string
	for _, entry := range term.spawned()[0].env {
		if entry.Key == sideChannelEnv {
			channel = entry.Value
		}
	}
	// The folder is gone with the program; a leaked tailer would still read what appears at its path.
	require.NoError(t, os.MkdirAll(filepath.Dir(channel), 0o700))
	appendTo(t, channel, `{"type":"agent_start"}`+"\n")
	time.Sleep(4 * sideChannelPollEvery)
	assert.Len(t, sink.all(), 1, "nothing arrives after the exit")
}

func TestASideChannelThatCannotBePreparedDoesNotBlockTheLaunch(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))
	term := newFakeTerminal()
	runtime := newTestRuntime(term).WithSideChannel(filepath.Join(blocker, "side"))
	require.NoError(t, runtime.Start(t.Context(), newTask(t), "/work", true, models.LaunchOptions{}, &recordingSink{}))
	assert.Equal(t, []string{testProgram, "--continue"}, term.spawned()[0].argv)
}

func TestTheSideChannelFolderIsRemovedWhenTheProgramEnds(t *testing.T) {
	dir := t.TempDir()
	term := newFakeTerminal()
	runtime := newTestRuntime(term).WithSideChannel(dir)
	task := newTask(t)
	require.NoError(t, runtime.Start(t.Context(), task, "/work", true, models.LaunchOptions{}, &recordingSink{}))
	assert.DirExists(t, filepath.Join(dir, task.String()))

	term.exit(task, int32Ptr(0))
	assert.NoDirExists(t, filepath.Join(dir, task.String()))
}

func TestTheSideChannelFolderIsRemovedOnStop(t *testing.T) {
	dir := t.TempDir()
	term := newFakeTerminal()
	runtime := newTestRuntime(term).WithSideChannel(dir)
	task := newTask(t)
	require.NoError(t, runtime.Start(t.Context(), task, "/work", true, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Stop(t.Context(), task))
	assert.NoDirExists(t, filepath.Join(dir, task.String()))
}

func TestARelaunchKeepsItsFolderWhenTheOldExitArrivesLate(t *testing.T) {
	dir := t.TempDir()
	term := newFakeTerminal()
	runtime := newTestRuntime(term).WithSideChannel(dir)
	task := newTask(t)
	require.NoError(t, runtime.Start(t.Context(), task, "/work", true, models.LaunchOptions{}, &recordingSink{}))
	// The record of the first launch ends; a second launch of the same task takes its place before the cleanup.
	runtime.mu.Lock()
	old := runtime.tasks[task]
	old.phase = phaseEnded
	runtime.mu.Unlock()
	require.NoError(t, runtime.Start(t.Context(), task, "/work", true, models.LaunchOptions{}, &recordingSink{}))

	runtime.removeSideChannel(task, old)
	assert.DirExists(t, filepath.Join(dir, task.String()))
}

// activityDriver loads the extension against a stand-in for pi's event bus and replays the bus events given as
// JSON in argv[3]: a list of [channel, payload] pairs.
const activityDriver = `
const [, , extension, script] = process.argv;
const handlers = {};
const pi = { on() {}, events: { on: (name, handler) => { handlers[name] = handler; } } };
(await import(extension)).default(pi);
for (const [channel, payload] of JSON.parse(script)) handlers[channel](payload);
`

// runExtension replays bus events through the embedded extension and returns the lines it wrote to the channel.
func runExtension(t *testing.T, script string) []string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	extension := filepath.Join(dir, extensionFileName)
	require.NoError(t, os.WriteFile(extension, sidechannel.PiExtension(), 0o600))
	driver := filepath.Join(dir, "driver.mjs")
	require.NoError(t, os.WriteFile(driver, []byte(activityDriver), 0o600))
	channel := filepath.Join(dir, "events.jsonl")

	cmd := exec.CommandContext(t.Context(), node, driver, extension, script)
	cmd.Env = append(os.Environ(), sideChannelEnv+"="+channel)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))

	data, err := os.ReadFile(channel)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestTheExtensionReportsTheBackgroundWorkOfTheJobsAndSubagents(t *testing.T) {
	lines := runExtension(t, `[
		["gentle-ai:jobs-sidebar", {"snapshot": {"jobs": [{"id": "a"}, {"status": "running"}, {"status": "exited"}]}}],
		["herdr:busy", {"active": true}],
		["herdr:busy", {"active": true}],
		["gentle-ai:jobs-sidebar", {"snapshot": {"jobs": []}}],
		["herdr:busy", {"active": false}]
	]`)

	// Only the running jobs count, an unchanged total is not repeated, and the last event clears the work.
	assert.Equal(t, []string{
		`{"type":"activity","active":2}`,
		`{"type":"activity","active":3}`,
		`{"type":"activity","active":1}`,
		`{"type":"activity","active":0}`,
	}, lines)
}

func TestTheExtensionIgnoresMalformedJobEntries(t *testing.T) {
	lines := runExtension(t, `[
		["gentle-ai:jobs-sidebar", {"snapshot": {"jobs": [null, 3, "x", {"status": "running"}]}}],
		["gentle-ai:jobs-sidebar", {"snapshot": null}],
		["gentle-ai:jobs-sidebar", null]
	]`)

	assert.Equal(t, []string{
		`{"type":"activity","active":1}`,
		`{"type":"activity","active":0}`,
	}, lines)
}

// The events the pi extension writes are the ones the master decodes. An irelay node writes the same extension, so its pi
// events read as a local run's: a name the extension writes that the master does not decode would be dropped on the node.
func TestPiExtensionEventsAreDecodedByTheMaster(t *testing.T) {
	t.Parallel()
	written := regexp.MustCompile(`\{ type: "([a-z_]+)"`).FindAllStringSubmatch(string(sidechannel.PiExtension()), -1)
	names := map[string]bool{}
	for _, match := range written {
		names[match[1]] = true
	}
	for _, want := range []string{"agent_start", "agent_settled", "dialog_start", "dialog_end", "activity"} {
		require.True(t, names[want], "the extension writes %s", want)
	}
	for name := range names {
		_, ok := DecodeSideLine([]byte(`{"type":"` + name + `","id":"x","title":"t"}`))
		assert.True(t, ok, "the master decodes the %s event the extension writes", name)
	}
}
