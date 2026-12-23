package inbound

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// A refused start on a node reaches the page in the language of the request, not in the Spanish text of the domain.
func TestActionTextTranslatesANodeRefusalForTheRequestLanguage(t *testing.T) {
	t.Parallel()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En})

	text := actionText(ctx, werrors.NodeAgentUnsupported())

	assert.Equal(t, "irelay nodes only run Claude Code, in terminal mode: choose Claude Code for this task or run it on this PC", text)
}

// A node that is not ready reaches the page translated, with the generic text when no specific refusal matches.
func TestActionTextTranslatesANotReadyNode(t *testing.T) {
	t.Parallel()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En})

	text := actionText(ctx, fmt.Errorf("%w: el nodo no respondió", werrors.ErrNodeNotReady))

	assert.Equal(t, "this step cannot run on the other PC right now: check that its irelay node is running, then try again", text)
}

// Any other failure shows its own text, as before, and a missing error shows nothing.
func TestActionTextKeepsTheTextOfOtherErrors(t *testing.T) {
	t.Parallel()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En})

	assert.Equal(t, "boom", actionText(ctx, errors.New("boom")))
	assert.Empty(t, actionText(ctx, nil))
}
