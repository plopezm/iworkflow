package application_test

import (
	"context"
	"sync"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// btwCall is one question the fake fork received.
type btwCall struct {
	taskID models.TaskID
	cwd    string
	prompt string
}

// btwRuntimeFake is the BtwRuntime port. ask decides what the fork does: it receives the context the use case
// cancels and the sink the events go to, and it returns the error Ask reports. A nil ask emits nothing and
// returns nil.
type btwRuntimeFake struct {
	outbound.BtwRuntime
	mu    sync.Mutex
	calls []btwCall
	ask   func(ctx context.Context, sink func(models.BtwEvent)) error
}

func (f *btwRuntimeFake) Ask(ctx context.Context, taskID models.TaskID, cwd string, question models.BtwQuestion, sink func(models.BtwEvent)) error {
	f.mu.Lock()
	f.calls = append(f.calls, btwCall{taskID: taskID, cwd: cwd, prompt: question.String()})
	f.mu.Unlock()
	if f.ask == nil {
		return nil
	}
	return f.ask(ctx, sink)
}

// asked returns the questions received so far, in order.
func (f *btwRuntimeFake) asked() []btwCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]btwCall(nil), f.calls...)
}

// btwAgentRuntimeFake answers only the capabilities of the runtime, which is all the btw use case reads from it.
type btwAgentRuntimeFake struct {
	outbound.AgentRuntime
	btw bool
}

func (r btwAgentRuntimeFake) RuntimeCapabilities(_ *models.RuntimeID) models.AgentCapabilities {
	capabilities := models.MinimalAgentCapabilities()
	capabilities.Btw = r.btw
	return capabilities
}
