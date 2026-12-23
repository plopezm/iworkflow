package application_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// Many sends to one conversation at the same time start one answer: the others are refused and record nothing. The answer is
// held until every send has been attempted, so the refusals really overlap the turn in progress.
func TestConcurrentSendsToOneConversationStartOneTurn(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	ctx := context.Background()
	release := make(chan struct{})
	env.runner.run = func(ctx context.Context, input application.RunInput) (application.RunResult, error) {
		select {
		case <-release:
			return application.RunResult{SessionID: input.SessionID, Text: "listo"}, nil
		case <-ctx.Done():
			return application.RunResult{}, fmt.Errorf("run bot: %w", ctx.Err())
		}
	}
	sessionID, err := env.turns.Send(ctx, "b1", "", "primera")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return env.turns.Running("b1", sessionID) }, 5*time.Second, 2*time.Millisecond)

	const senders = 16
	var accepted, refused atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < senders; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, sendErr := env.turns.Send(ctx, "b1", sessionID, "otra")
			switch {
			case sendErr == nil:
				accepted.Add(1)
			case errors.Is(sendErr, berrors.ErrTurnInProgress):
				refused.Add(1)
			default:
				t.Errorf("unexpected error: %v", sendErr)
			}
		}()
	}
	wg.Wait()
	close(release)
	waitIdle(t, env, sessionID)

	assert.Zero(t, accepted.Load(), "no send starts a second turn while the first is in progress")
	assert.Equal(t, int32(senders), refused.Load())
	assert.Len(t, env.runner.Inputs(), 1, "one turn ran")
	assert.Len(t, transcriptOf(t, env, sessionID), 1, "only the first message: the refused ones are not recorded")
}
