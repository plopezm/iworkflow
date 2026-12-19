package components

import (
	"context"
	"strconv"

	"github.com/a-h/templ"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// btwPollAttrs is the refresh of a streaming thread: it asks for itself every 600 ms and morphs its own root, so the
// open state and the selection survive. A thread that is not streaming carries no refresh.
func btwPollAttrs(view state.BtwThreadView) templ.Attributes {
	if !view.Streaming {
		return templ.Attributes{}
	}
	return templ.Attributes{
		"hx-get":     view.Poll(),
		"hx-trigger": "every 600ms",
		"hx-sync":    "this:replace",
		"hx-swap":    "morph:outerHTML",
	}
}

// btwModeAttrs marks a composer whose runtime answers btw questions: its mode starts off. The browser script moves it
// between off and on; the server never reads it back.
func btwModeAttrs(view state.ComposerView) templ.Attributes {
	if !view.CanBtw {
		return templ.Attributes{}
	}
	return templ.Attributes{"data-btw-mode": "off"}
}

// btwForkLabel is the separator above the thread: when it was forked, in HH:MM.
func btwForkLabel(ctx context.Context, at string) string {
	return msgBtwFork.Fmt(ctx, map[string]string{"time": at})
}

// btwCountLabel is the number of messages of the thread and the note that it is discarded.
func btwCountLabel(ctx context.Context, view state.BtwThreadView) string {
	return msgBtwCount.Fmt(ctx, map[string]string{"n": strconv.Itoa(view.MessageCount())})
}

// btwFooterLabel says the thread is read-only and what its tokens cost, when the runtime reported them.
func btwFooterLabel(ctx context.Context, view state.BtwThreadView) string {
	if view.Tokens <= 0 {
		return msgBtwReadOnly.T(ctx)
	}
	return msgBtwTokens.Fmt(ctx, map[string]string{"tokens": state.BtwTokensLabel(view.Tokens)})
}

// btwFailure is the text of a failed turn: the reason the runtime gave, or a plain note when it gave none.
func btwFailure(ctx context.Context, turn state.BtwTurnView) string {
	if turn.Error != "" {
		return turn.Error
	}
	return msgBtwFailed.T(ctx)
}
