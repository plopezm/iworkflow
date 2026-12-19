package claude

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// feedFixture runs one fixture of testdata/btw through a fresh parser and returns every event it produced.
func feedFixture(t *testing.T, name string) []models.BtwEvent {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "btw", name))
	require.NoError(t, err)
	return feedLines(t, string(raw))
}

// feedLines frames the input into lines the way the runtime does and returns the events of the parser.
func feedLines(t *testing.T, input string) []models.BtwEvent {
	t.Helper()
	parser := newBtwStreamParser()
	var events []models.BtwEvent
	require.NoError(t, forEachLine(bytes.NewReader([]byte(input)), btwMaxLineBytes, func(line string) {
		events = append(events, parser.feed(line)...)
	}))
	return events
}

// requireOneTerminalLast asserts the invariant of an answer: exactly one terminal event, and it is the last one.
func requireOneTerminalLast(t *testing.T, events []models.BtwEvent) {
	t.Helper()
	require.NotEmpty(t, events)
	terminals := 0
	for _, event := range events {
		if event.Kind.Terminal() {
			terminals++
		}
	}
	require.Equal(t, 1, terminals, "events: %+v", events)
	assert.True(t, events[len(events)-1].Kind.Terminal(), "the terminal event must be last: %+v", events)
}

func TestBtwArgsRunAReadOnlyForkWithThePromptAfterTheSeparator(t *testing.T) {
	require.Equal(t, []string{
		"-p", "--continue", "--fork-session", "--no-session-persistence",
		"--tools", "Read,Grep,Glob", "--strict-mcp-config",
		"--settings", `{"disableAllHooks":true}`, "--disable-slash-commands",
		"--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--", "¿qué hay en main.go?",
	}, btwArgs("¿qué hay en main.go?"))
}

func TestBtwArgsNeverGrantWriteToolsOrMCPServers(t *testing.T) {
	args := btwArgs("cualquier cosa")

	tools := args[indexOf(t, args, "--tools")+1]
	assert.Equal(t, "Read,Grep,Glob", tools)
	for _, forbidden := range []string{"Edit", "Write", "MultiEdit", "NotebookEdit", "Bash"} {
		assert.NotContains(t, tools, forbidden)
	}
	assert.Contains(t, args, "--strict-mcp-config")
	assert.NotContains(t, args, "--mcp-config")
	assert.Contains(t, args, "--fork-session")
	assert.Contains(t, args, "--no-session-persistence")
}

// The fork inherits the user's settings. Their hooks (memory capture, telemetry, review gates) would record the
// side question outside the task and break "no new context", so the fork runs with every hook disabled.
func TestBtwArgsDisableEveryHookAndSlashCommandOfTheUserSettings(t *testing.T) {
	args := btwArgs("cualquier cosa")

	settings := args[indexOf(t, args, "--settings")+1]
	assert.JSONEq(t, `{"disableAllHooks":true}`, settings)
	assert.Contains(t, args, "--disable-slash-commands")
	assert.Less(t, indexOf(t, args, "--settings"), indexOf(t, args, "--"), "options must precede the separator")
}

func TestBtwArgsKeepAPromptThatLooksLikeAFlagAsAPositionalArgument(t *testing.T) {
	for _, prompt := range []string{"--dangerously-skip-permissions", "-p", "--", "x"} {
		args := btwArgs(prompt)
		require.GreaterOrEqual(t, len(args), 2)
		assert.Equal(t, "--", args[len(args)-2], prompt)
		assert.Equal(t, prompt, args[len(args)-1])
	}
}

func indexOf(t *testing.T, values []string, want string) int {
	t.Helper()
	for index, value := range values {
		if value == want {
			return index
		}
	}
	require.Failf(t, "missing argument", "%q not in %v", want, values)
	return -1
}

func TestBtwStreamParserMapsEachFixtureToItsEvents(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		want    []models.BtwEvent
	}{
		{
			name:    "text deltas stream in order and the result closes with its usage",
			fixture: "delta_and_result.jsonl",
			want: []models.BtwEvent{
				models.NewBtwDelta("Hola"),
				models.NewBtwDelta(" mundo"),
				models.NewBtwDone(120),
			},
		},
		{
			name:    "an error result fails with the message of the result",
			fixture: "error_result.jsonl",
			want:    []models.BtwEvent{models.NewBtwFailed("Prompt is too long")},
		},
		{
			name:    "without partial messages the final assistant text is emitted once",
			fixture: "missing_partials.jsonl",
			want: []models.BtwEvent{
				models.NewBtwDelta("Hay tres ficheros."),
				models.NewBtwDone(42),
			},
		},
		{
			name:    "lines that are not records are skipped",
			fixture: "garbage.jsonl",
			want: []models.BtwEvent{
				models.NewBtwDelta("ok"),
				models.NewBtwDone(2),
			},
		},
		{
			name:    "output of a subagent is not part of the answer",
			fixture: "subagent_text.jsonl",
			want: []models.BtwEvent{
				models.NewBtwDelta("principal"),
				models.NewBtwDone(7),
			},
		},
		{
			name:    "a successful result without text fails as an empty answer",
			fixture: "empty_result.jsonl",
			want:    []models.BtwEvent{models.NewBtwFailed("la respuesta llegó vacía")},
		},
		{
			name:    "nothing is emitted after the first result",
			fixture: "lines_after_result.jsonl",
			want: []models.BtwEvent{
				models.NewBtwDelta("antes"),
				models.NewBtwDone(4),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			events := feedFixture(t, tc.fixture)

			assert.Equal(t, tc.want, events)
			requireOneTerminalLast(t, events)
		})
	}
}

func TestBtwStreamParserNamesTheSubtypeOfAnErrorWithoutText(t *testing.T) {
	events := feedLines(t, `{"type":"result","subtype":"error_max_turns","is_error":true}`+"\n")

	assert.Equal(t, []models.BtwEvent{models.NewBtwFailed("el fork terminó con error (error_max_turns)")}, events)
}

func TestBtwStreamParserIgnoresRecordsItDoesNotKnow(t *testing.T) {
	input := strings.Join([]string{
		`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed"}}`,
		`{"type":"system","subtype":"hook_response","hook_name":"x"}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"..."}]}}`,
		`{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"pienso"}}}`,
		`{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hecho"}}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"hecho","usage":{"input_tokens":1,"output_tokens":2}}`,
	}, "\n") + "\n"

	events := feedLines(t, input)

	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("hecho"), models.NewBtwDone(3)}, events)
}

func TestForEachLineFramesLinesWithinTheLimit(t *testing.T) {
	long := strings.Repeat("x", 40)
	tests := []struct {
		name  string
		input string
		limit int
		want  []string
	}{
		{name: "lines are passed in order without their endings", input: "a\nbb\n", limit: 8, want: []string{"a", "bb"}},
		{name: "CRLF endings are stripped", input: "a\r\n", limit: 8, want: []string{"a"}},
		{name: "a line exactly at the limit is kept", input: strings.Repeat("y", 16) + "\n", limit: 16, want: []string{strings.Repeat("y", 16)}},
		{name: "a final line without ending is kept", input: "a\nlast", limit: 16, want: []string{"a", "last"}},
		{name: "an oversized line is dropped and reading goes on", input: "first\n" + long + "\nthird\n", limit: 16, want: []string{"first", "third"}},
		{name: "an oversized line without ending is dropped", input: "ok\n" + long, limit: 16, want: []string{"ok"}},
		{name: "a line far over the limit is dropped whatever its length", input: long + "\nnext\n", limit: 4, want: []string{"next"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			require.NoError(t, forEachLine(bytes.NewReader([]byte(tc.input)), tc.limit, func(line string) {
				got = append(got, line)
			}))

			assert.Equal(t, tc.want, got)
		})
	}
}

func TestBtwStreamParserNeverSeesAnOversizedLine(t *testing.T) {
	// A line far over the runtime limit must not reach the parser, and the lines after it must still parse.
	huge := `{"type":"assistant","message":{"content":[{"type":"text","text":"` + strings.Repeat("z", btwMaxLineBytes+1) + `"}]}}`
	input := huge + "\n" + `{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"sí"}}}` + "\n" +
		`{"type":"result","subtype":"success","is_error":false,"result":"sí","usage":{"input_tokens":1,"output_tokens":1}}` + "\n"

	events := feedLines(t, input)

	assert.Equal(t, []models.BtwEvent{models.NewBtwDelta("sí"), models.NewBtwDone(2)}, events)
	requireOneTerminalLast(t, events)
}

func TestClaudeDeclaresBtwForEveryRuntimeCapabilityQuery(t *testing.T) {
	adapter := NewStreamRuntimeAdapter("claude")
	taskID, err := models.NewTaskID()
	require.NoError(t, err)

	assert.True(t, adapter.RuntimeCapabilities(nil).Btw)
	assert.True(t, adapter.Capabilities(taskID).Btw)
	assert.True(t, capabilities().Btw)
}
