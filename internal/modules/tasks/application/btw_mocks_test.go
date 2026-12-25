package application_test

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// btwUUIDs gives the btw use case the ids of its questions.
var btwUUIDs = application.UUIDGenerator(uuid.NewRandom)

// errBtwStoreDown is the error the store fake returns when it is told to refuse a write.
var errBtwStoreDown = errors.New("the btw store is down")

// btwStoreFake is the BtwQuestionRepository port. Rows keep their insertion order, which is the order they were asked in;
// addErr makes Add fail, and
// finishFailures makes the first Finish calls fail before one writes. finishCalls counts every Finish call.
type btwStoreFake struct {
	mu             sync.Mutex
	rows           []models.StoredBtwQuestion
	addErr         error
	finishFailures int
	finishTotal    int
	beforeFinish   func()
}

func newBtwStoreFake() *btwStoreFake {
	return &btwStoreFake{}
}

func (s *btwStoreFake) Add(_ context.Context, question models.StoredBtwQuestion) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.addErr != nil {
		return s.addErr
	}
	s.rows = append(s.rows, question)
	return nil
}

func (s *btwStoreFake) Finish(_ context.Context, id string, status models.BtwTurnStatus, answer string, errText string, endedAt time.Time) error {
	if s.beforeFinish != nil {
		s.beforeFinish()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finishTotal++
	if s.finishFailures > 0 {
		s.finishFailures--
		return errBtwStoreDown
	}
	for i := range s.rows {
		if s.rows[i].ID == id && s.rows[i].Status == models.BtwTurnStreaming {
			s.rows[i].Status = status
			s.rows[i].Answer = answer
			s.rows[i].Error = errText
			s.rows[i].EndedAt = &endedAt
		}
	}
	return nil
}

func (s *btwStoreFake) ListByTask(_ context.Context, taskID models.TaskID) ([]models.StoredBtwQuestion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var listed []models.StoredBtwQuestion
	for i := len(s.rows) - 1; i >= 0; i-- {
		if s.rows[i].TaskID == taskID {
			listed = append(listed, s.rows[i])
		}
	}
	return listed, nil
}

// ListByConversation returns the turns of the conversation of the task, oldest first, as the store does.
func (s *btwStoreFake) ListByConversation(_ context.Context, taskID models.TaskID, conversationID string) ([]models.StoredBtwQuestion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var turns []models.StoredBtwQuestion
	for _, row := range s.rows {
		if row.TaskID == taskID && row.ConversationID == conversationID {
			turns = append(turns, row)
		}
	}
	return turns, nil
}

func (s *btwStoreFake) FailStreaming(_ context.Context, message string, endedAt time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	failed := 0
	for i := range s.rows {
		if s.rows[i].Status == models.BtwTurnStreaming {
			s.rows[i].Status = models.BtwTurnFailed
			s.rows[i].Error = message
			s.rows[i].EndedAt = &endedAt
			failed++
		}
	}
	return failed, nil
}

// DeleteByTask removes every question of the task, as the store does; the questions of other tasks stay.
func (s *btwStoreFake) DeleteByTask(_ context.Context, taskID models.TaskID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept []models.StoredBtwQuestion
	for _, row := range s.rows {
		if row.TaskID != taskID {
			kept = append(kept, row)
		}
	}
	s.rows = kept
	return nil
}

// finishCalls returns how many times Finish was called, failed or not.
func (s *btwStoreFake) finishCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finishTotal
}

// all returns every stored row in insertion order.
func (s *btwStoreFake) all() []models.StoredBtwQuestion {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]models.StoredBtwQuestion(nil), s.rows...)
}

// btwCall is one question the fake fork received.
type btwCall struct {
	taskID    models.TaskID
	cwd       string
	sessionID string
	prompt    string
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

func (f *btwRuntimeFake) Ask(ctx context.Context, taskID models.TaskID, cwd string, sessionID string, question models.BtwQuestion, sink func(models.BtwEvent)) error {
	f.mu.Lock()
	f.calls = append(f.calls, btwCall{taskID: taskID, cwd: cwd, sessionID: sessionID, prompt: question.String()})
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

// BtwAvailable answers the btw of the launch of a task that names no runtime: the same flag, as a runtime with btw launches.
func (r btwAgentRuntimeFake) BtwAvailable(models.TaskID) bool {
	return r.btw
}
