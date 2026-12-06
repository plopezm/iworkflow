package pages_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/pages"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The cancel of the create tab closes its own tab instead of navigating to the board.
func TestTaskCreatePageCancelClosesOwnTab(t *testing.T) {
	html := renderIn(t, i18n.Locale("en"), pages.TaskCreatePage(state.CreateForm{Scope: "sc1"}))

	assert.Contains(t, html, "data-dock-close-self")
}
