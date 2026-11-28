package app

import (
	"context"
	"errors"
	"fmt"
	"sync"

	hooksoutbound "iworkflow/internal/modules/task_hooks/domain/ports/outbound"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

var errExplainerNotBound = errors.New("the agent session of the diff explainer is not bound")

// diffExplainerBridge gives the tasks module its explainer over the ephemeral agent session of the task hooks. The
// session needs the agent runtime of the tasks module, which does not exist when the module is built, so the
// composition root binds it afterwards. A request carries no override, so the run uses the default model.
type diffExplainerBridge struct {
	mu      sync.RWMutex
	session hooksoutbound.AgentSession
}

var _ tasksoutbound.DiffExplainer = (*diffExplainerBridge)(nil)

// Bind sets the agent session the explanations run in.
func (b *diffExplainerBridge) Bind(session hooksoutbound.AgentSession) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.session = session
}

// Explain runs the prompt in an ephemeral session of the directory and returns its last answer.
func (b *diffExplainerBridge) Explain(ctx context.Context, dir string, prompt string) (string, error) {
	b.mu.RLock()
	session := b.session
	b.mu.RUnlock()
	if session == nil {
		return "", errExplainerNotBound
	}
	result, err := session.Run(ctx, hooksoutbound.AgentSessionRequest{Dir: dir, Prompt: prompt})
	if err != nil {
		return "", fmt.Errorf("run the explanation session: %w", err)
	}
	if result.Failed {
		return "", fmt.Errorf("the explanation session failed: %s", result.FailureReason)
	}
	return result.Text, nil
}
