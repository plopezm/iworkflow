package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

func oneDoneThread() state.BtwThreadView {
	return state.BtwThreadView{
		TaskID:      "t1",
		ForkedAt:    "14:32",
		Turns:       []state.BtwTurnView{{Question: "¿Por qué Elements?", Answer: "Mantiene el formulario en tu página.", Status: state.BtwDone}},
		Tokens:      1200,
		AskPath:     "/tasks/t1/btw",
		PollPath:    "/tasks/t1/btw",
		DiscardPath: "/tasks/t1/btw",
	}
}

func TestBtwSlotWithoutThreadRendersTheEmptyPlaceholder(t *testing.T) {
	t.Parallel()
	body := renderComposerIn(t, i18n.Es, components.BtwSlot("t1", state.BtwThreadView{}))

	assert.Contains(t, body, `id="btw-thread-t1"`, "the placeholder keeps the id the thread replaces")
	assert.Contains(t, body, "data-btw-slot")
	assert.NotContains(t, body, "<details", "an empty slot renders no thread")
}

func TestBtwThreadRendersOneDoneTurnAsAGhostThread(t *testing.T) {
	t.Parallel()
	body := renderComposerIn(t, i18n.Es, components.BtwThread(oneDoneThread()))

	assert.Contains(t, body, `id="btw-thread-t1"`)
	assert.Contains(t, body, `<details class="btw-thread" open`, "the thread opens by default")
	assert.Contains(t, body, "btw · fuera del chat")
	assert.Contains(t, body, "2 mensajes · quedan en Preguntas btw")
	assert.Contains(t, body, "btw · bifurcado a las 14:32")
	assert.Contains(t, body, `aria-label="Descartar el hilo btw"`)
	assert.Contains(t, body, `hx-delete="/tasks/t1/btw"`)
	assert.Contains(t, body, "Solo lectura · 1,2k tokens aparte")
	assert.Contains(t, body, "Copiar")
	assert.Contains(t, body, "Enviar al agente…")
	assert.Contains(t, body, `hx-disinherit="hx-swap"`, "inner controls do not inherit the region's morph")
	assert.NotContains(t, body, "hx-trigger", "a finished thread does not poll")
	assert.NotContains(t, body, "btw-caret", "no caret once the answer is done")
}

func TestBtwThreadStreamingTurnPollsAndMorphsItsOwnRoot(t *testing.T) {
	t.Parallel()
	view := oneDoneThread()
	view.Streaming = true
	view.Turns[0].Status = state.BtwStreaming
	view.Turns[0].Answer = "Porque"
	body := renderComposerIn(t, i18n.Es, components.BtwThread(view))

	head := body[:strings.Index(body, ">")]
	assert.Contains(t, head, `hx-get="/tasks/t1/btw"`, "the poll is on the root, which the answer replaces")
	assert.Contains(t, head, `hx-trigger="every 600ms"`)
	assert.Contains(t, head, `hx-sync="this:replace"`)
	assert.Contains(t, head, `hx-swap="morph:outerHTML"`, "a refresh morphs the thread, keeping the open state")
	assert.Contains(t, body, `class="btw-caret"`, "the answer shows a caret while it streams")
}

func TestBtwThreadFailedTurnShowsTheErrorWithoutCaretOrPoll(t *testing.T) {
	t.Parallel()
	view := oneDoneThread()
	view.Turns[0] = state.BtwTurnView{Question: "¿Y ahora?", Status: state.BtwFailed, Error: "el runtime no respondió"}
	body := renderComposerIn(t, i18n.Es, components.BtwThread(view))

	assert.Contains(t, body, "el runtime no respondió")
	assert.NotContains(t, body, "btw-caret")
	assert.NotContains(t, body, "hx-trigger")
	assert.NotContains(t, body, "data-btw-answer", "a failed turn has no answer to copy or move")
}

func TestComposerWithoutBtwCapabilityRendersNoEntry(t *testing.T) {
	t.Parallel()
	body := renderComposerIn(t, i18n.En, components.Composer(state.ComposerView{TaskID: "t1"}))

	assert.NotContains(t, body, "data-btw-entry")
	assert.NotContains(t, body, "data-btw-form")
	assert.NotContains(t, body, "/tasks/t1/btw")
	assert.NotContains(t, body, "data-btw-mode")
	assert.Contains(t, body, `hx-post="/tasks/t1/messages"`, "the normal form is still there")
}

func TestComposerWithBtwCapabilityRendersTheReadOnlyFormWithoutAButton(t *testing.T) {
	t.Parallel()
	view := state.NewComposerView("", "t1", state.Transcript{}).WithBtw(true)
	body := renderComposerIn(t, i18n.Es, components.Composer(view))

	assert.Contains(t, body, `data-btw-mode="off"`, "the mode starts off")
	assert.NotContains(t, body, "data-btw-entry", "the composer has no /btw button: Alt+B and /btw in the message box enter the mode")
	assert.NotContains(t, body, "btw-entry-row", "no empty row is left where the button was")
	assert.NotContains(t, body, `aria-keyshortcuts="Alt+B"`, "the button is gone with its shortcut label")
	assert.Contains(t, body, `hx-post="/tasks/t1/btw"`)
	assert.Contains(t, body, `hx-target="#btw-thread-t1"`)
	assert.Contains(t, body, `hx-delete="/tasks/t1/btw"`, "Salir discards the thread")
	assert.Contains(t, body, "Modo btw")
	assert.Contains(t, body, "Solo lectura. El agente no verá estos mensajes.")
	assert.Contains(t, body, `placeholder="Pregunta algo sobre este contexto…"`)
	assert.Contains(t, body, "Preguntar")
	assert.Contains(t, body, "<kbd")
	assert.Contains(t, body, `name="message"`)
	assert.Contains(t, body, `hx-post="/tasks/t1/messages"`, "the normal form stays")
}

func TestTranscriptPanelPlacesTheThreadAfterTheTranscriptOutsideItsMorph(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{Task: dto.TaskDTO{ID: "t1"}, CanBtw: true, Btw: oneDoneThread()}
	body := renderComposerIn(t, i18n.Es, components.TranscriptPanel(view))

	transcript := strings.Index(body, `id="task-transcript"`)
	thread := strings.Index(body, `id="btw-thread-t1"`)
	assert.Positive(t, transcript)
	assert.Greater(t, thread, transcript, "the thread sits below the transcript, not inside its morph target")
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`, "the transcript keeps its own refresh")
}

func TestTranscriptPanelRendersNoBtwSlotWithoutCapability(t *testing.T) {
	t.Parallel()
	view := state.TaskDetailView{Task: dto.TaskDTO{ID: "t1"}}
	body := renderComposerIn(t, i18n.En, components.TranscriptPanel(view))

	assert.NotContains(t, body, "btw-thread-t1")
	assert.NotContains(t, body, "data-btw-slot")
}

func TestBtwThreadRendersTheAnswerMarkdownAndKeepsItsSourceForCopy(t *testing.T) {
	t.Parallel()
	view := oneDoneThread()
	view.Turns[0].Answer = "**Grafo:** <script>x</script>"
	body := renderComposerIn(t, i18n.Es, components.BtwThread(view))

	assert.Contains(t, body, "<strong>Grafo:</strong>")
	assert.NotContains(t, body, "<script>", "raw HTML is escaped")
	assert.Contains(t, body, `data-btw-source="**Grafo:** &lt;script&gt;x&lt;/script&gt;"`)
}
