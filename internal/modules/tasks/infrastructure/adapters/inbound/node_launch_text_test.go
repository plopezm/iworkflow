package inbound

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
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

	assert.Equal(t, "irelay nodes run only Claude Code, pi and gentle-shell, in terminal mode: choose one of them for this task or run it on this PC", text)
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

// The generic text of a node that is not ready hides the cause from the user, so the cause is logged where the text is
// replaced, with the credentials of its remote removed. A merge and a discard both reach the page through actionText.
func TestActionTextLogsTheCauseOfAGenericNodeRefusalRedacted(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En})
	cause := fmt.Errorf("%w: el nodo no respondió a borrar el worktree: %w", werrors.ErrNodeNotReady,
		errors.New("fatal: unable to access 'https://deploy:S3cret@git.example.test/r.git/'"))

	text := actionText(ctx, cause)

	assert.Equal(t, "this step cannot run on the other PC right now: check that its irelay node is running, then try again", text)
	assert.Contains(t, logs.String(), "el nodo no respondió a borrar el worktree", "the original cause is logged")
	assert.NotContains(t, logs.String(), "S3cret", "the credentials of the remote never reach the log")
}

// A refusal that already says its cause to the user (a result not synced yet) is not logged: nothing was replaced.
func TestActionTextDoesNotLogASpecificNodeRefusal(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En})

	text := actionText(ctx, fmt.Errorf("%w: %w", werrors.ErrNodeNotReady, werrors.NodeResultNotSynced()))

	assert.NotEmpty(t, text)
	assert.Empty(t, logs.String())
}
