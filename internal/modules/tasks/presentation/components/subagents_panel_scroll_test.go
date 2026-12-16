package components_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The element of a subagents tab that refreshes itself is also the one that scrolls: a long team or log must not be
// cut at the height of the tab.
func scrollingRoot(t *testing.T, body string, id string) {
	t.Helper()
	root := regexp.MustCompile(`<div[^>]*id="` + id + `"[^>]*>`).FindString(body)
	if assert.NotEmpty(t, root, "the body has its root element") {
		assert.Regexp(t, `class="[^"]*\boverflow-y-auto\b`, root, "the root scrolls vertically")
		assert.Regexp(t, `class="[^"]*\bh-full\b`, root, "the root is as tall as the tab")
		assert.Regexp(t, `class="[^"]*\bmin-h-0\b`, root, "the root may shrink below its content")
	}
}

func TestSubagentsBodyScrollsVertically(t *testing.T) {
	t.Parallel()
	view := state.NewSubagentsView("s1", "t1", []dto.SubagentDTO{{ID: "a1", Agent: "worker", Status: "running"}})

	scrollingRoot(t, renderIn(t, i18n.En, components.SubagentsBody(view)), "task-subagents-body-s1")
}

func TestSubagentsBodyScrollsWhenEmpty(t *testing.T) {
	t.Parallel()
	view := state.NewSubagentsView("s1", "t1", nil)

	scrollingRoot(t, renderIn(t, i18n.En, components.SubagentsBody(view)), "task-subagents-body-s1")
}

func TestSubagentLogBodyScrollsVertically(t *testing.T) {
	t.Parallel()
	view := state.NewSubagentLogView("s1", "t1", []dto.SubagentDTO{{ID: "a1", Agent: "worker", Status: "running"}}, "a1")

	scrollingRoot(t, renderIn(t, i18n.En, components.SubagentLogBody(view)), "subagent-log-body-s1")
}
