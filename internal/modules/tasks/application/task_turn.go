package application

import (
	"context"
	"fmt"
	"sync"

	"iworkflow/internal/modules/tasks/domain/models"
)

// taskTurns serializes the steps that change the node worktree of a task: a result sync (NodeResultSync) and the steps that
// make the worktree live again (ResumeTask, NewSession). A step holds the turn of its task from its first read of the worktree
// until it is done, so no two of them interleave. The zero value is ready to use.
type taskTurns struct {
	mu sync.Mutex
	// slots holds the turn of each task that a step holds or waits for; a slot is dropped when its last user leaves.
	slots map[models.TaskID]*syncSlot
}

// syncSlot is the turn of one task: the channel holds a token while a step of the task runs. users counts the steps that hold
// or wait for the token.
type syncSlot struct {
	turn  chan struct{}
	users int
}

// acquire takes the turn of the task, waiting for the steps of it that run. It returns the function that gives the turn back.
// It gives up when ctx ends first.
func (t *taskTurns) acquire(ctx context.Context, id models.TaskID) (func(), error) {
	t.mu.Lock()
	if t.slots == nil {
		t.slots = make(map[models.TaskID]*syncSlot)
	}
	slot := t.slots[id]
	if slot == nil {
		slot = &syncSlot{turn: make(chan struct{}, 1)}
		t.slots[id] = slot
	}
	slot.users++
	t.mu.Unlock()
	select {
	case slot.turn <- struct{}{}:
		return func() {
			<-slot.turn
			t.leave(id, slot)
		}, nil
	case <-ctx.Done():
		t.leave(id, slot)
		return nil, fmt.Errorf("wait for the turn of the task: %w", ctx.Err())
	}
}

// leave records that one step of the task is done with its slot, and drops the slot when no step of the task is left.
func (t *taskTurns) leave(id models.TaskID, slot *syncSlot) {
	t.mu.Lock()
	defer t.mu.Unlock()
	slot.users--
	if slot.users == 0 {
		delete(t.slots, id)
	}
}
