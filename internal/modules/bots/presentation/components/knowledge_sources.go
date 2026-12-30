//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package components

import (
	"context"
	"io"

	"github.com/a-h/templ"

	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/modules/bots/presentation/state"
)

// KnowledgePickerTarget is the picker of one bot's knowledge sources. It browses the server; a file or a folder it chooses
// becomes a source through the module's Choose, and its field is the sources card, refreshed out of band. load reads the card.
func KnowledgePickerTarget(botID string, load func(context.Context) state.KnowledgeSourcesScreen) folderpicker.Target {
	var target folderpicker.Target
	target = folderpicker.Target{
		Title:     msgKnowledgePickerTitle,
		Base:      state.BotKnowledgePickerURL(botID),
		Container: state.KnowledgePickerID,
		Input:     "path",
		Field: func(_ string, oob bool) templ.Component {
			return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
				return KnowledgeSourcesCard(load(ctx), target, oob).Render(ctx, w)
			})
		},
	}
	return target
}

// knowledgeSourcesAttrs are the attributes of the card: its id, and while an ingest runs, its own refresh, morphed and replaced
// in place so the open picker and the focus are kept. oob marks the card for an out-of-band morph.
func knowledgeSourcesAttrs(screen state.KnowledgeSourcesScreen, oob bool) templ.Attributes {
	attrs := templ.Attributes{"id": state.KnowledgeSourcesID, "data-knowledge-sources": ""}
	if oob {
		attrs["hx-swap-oob"] = "morph"
	}
	if screen.Running() {
		attrs["hx-get"] = state.BotKnowledgeSourcesURL(screen.BotID)
		attrs["hx-trigger"] = "every 2s"
		attrs["hx-swap"] = "morph:outerHTML"
		attrs["hx-sync"] = "this:replace"
	}
	return attrs
}

// knowledgeJobStatusText is the status of an ingest in the language of the request.
func knowledgeJobStatusText(ctx context.Context, status state.KnowledgeJobStatus) string {
	switch status {
	case state.KnowledgeJobRunning:
		return msgKnowledgeRunning.T(ctx)
	case state.KnowledgeJobFailed:
		return msgKnowledgeFailed.T(ctx)
	}
	return msgKnowledgeDone.T(ctx)
}

// knowledgeJobTone is the badge tone of an ingest status.
func knowledgeJobTone(status state.KnowledgeJobStatus) string {
	switch status {
	case state.KnowledgeJobRunning:
		return "info"
	case state.KnowledgeJobFailed:
		return "warn"
	}
	return "ok"
}

// knowledgeRowLabel names a source of the card: its kind in the language of the screen, then its locator. A kind the card does not
// name is shown as the store names it.
func knowledgeRowLabel(ctx context.Context, kind string, locator string) string {
	name := kind
	switch kind {
	case "text":
		name = msgKnowledgeKindText.T(ctx)
	case "url":
		name = msgKnowledgeKindURL.T(ctx)
	case "file":
		name = msgKnowledgeKindFile.T(ctx)
	case "folder":
		name = msgKnowledgeKindFolder.T(ctx)
	}
	return name + ": " + locator
}
