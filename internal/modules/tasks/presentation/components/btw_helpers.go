package components

import (
	"context"

	"github.com/a-h/templ"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// btwModeAttrs marks a composer whose runtime answers btw questions: its mode starts off. The browser script moves it
// between off and on; the server never reads it back.
func btwModeAttrs(view state.ComposerView) templ.Attributes {
	if !view.CanBtw {
		return templ.Attributes{}
	}
	return templ.Attributes{"data-btw-mode": "off"}
}

// btwFailure is the text of a failed turn: the reason the runtime gave, or a plain note when it gave none.
func btwFailure(ctx context.Context, turn state.BtwTurnView) string {
	if turn.Error != "" {
		return turn.Error
	}
	return msgBtwFailed.T(ctx)
}
