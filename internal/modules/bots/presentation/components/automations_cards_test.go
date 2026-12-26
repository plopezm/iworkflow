package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The automations tab (S7) is two cards: the scheduled tasks, with their new button in the head, and the runs. The schedule
// editor opens as a card too. The live part still polls the same element.

func schedulesWithOneTaskAndOneRun() state.SchedulesScreen {
	return state.SchedulesScreen{BotID: "bot-a", BotName: "Atlas",
		Rows: []state.ScheduleRow{{ID: "s1", Name: "Informe diario", Prompt: "Resume", Recurring: true, When: "0 9 * * *",
			Status: state.ScheduleActive, NextRun: "mañana 09:00"}},
		Executions: []state.ExecutionRow{{ID: "e1", ScheduleName: "Informe diario", Origin: "scheduled",
			Status: state.ExecutionSucceeded, StartedAt: "09:00", FinishedAt: "09:02"}},
	}
}

func TestScheduledTasksAreACardWithTheNewButtonInTheHead(t *testing.T) {
	html := renderES(t, Schedules(schedulesWithOneTaskAndOneRun()))
	card := cardOf(t, html, "data-schedule-rows")

	assert.Contains(t, card, `class="sidebar-card-head`, "the card has its head")
	assert.Contains(t, card, ">Tareas programadas<", "the card is titled Tareas programadas")
	assert.Contains(t, card, "data-schedules-create", "the new button sits in the card head")
	assert.Contains(t, card, `data-schedule="s1"`, "the schedule is a row of the card")
}

func TestRunsAreACardOfTheirOwn(t *testing.T) {
	html := renderES(t, Schedules(schedulesWithOneTaskAndOneRun()))
	card := cardOf(t, html, "data-schedule-execution-rows")

	assert.Contains(t, card, `class="sidebar-card-head`, "the runs card has its head")
	assert.Contains(t, card, ">Ejecuciones<", "the card is titled Ejecuciones")
	assert.Contains(t, card, `data-execution="e1"`, "the run is a row of the card")
}

func TestScheduleEditorOpensAsACard(t *testing.T) {
	view := schedulesWithOneTaskAndOneRun()
	view.Editor = &state.ScheduleForm{Name: "Nueva"}
	html := renderES(t, Schedules(view))
	card := cardOf(t, html, "data-schedule-editor")

	assert.Contains(t, card, `class="sidebar-card-head`, "the editor card has its head")
	assert.Contains(t, html, `data-schedules-status`, "the status place keeps its hook")
}
