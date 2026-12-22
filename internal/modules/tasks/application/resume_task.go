//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"sync"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// ResumeTask restarts the agent of a stopped task in its existing worktree, continuing its previous session,
// and leaves the task idle. It is the manual resume and the step the rate-limit sweep runs for each due task.
//
// It does not go through the start claim: a resume starts from a stopped status, while the claim only moves
// backlog tasks (Rust parity). Two resumes of the same task never overlap: a second call while the first is
// still starting the agent is rejected (new behavior, the Rust version has no such guard).
type ResumeTask struct {
	lifecycle      *TaskLifecycle
	worktrees      outbound.Worktree
	runtime        outbound.AgentRuntime
	launchSettings outbound.LaunchSettings
	sink           inbound.AgentEventSink
	related        *PrepareRelatedLaunch

	// mu guards inFlight. It is never held while the agent is started.
	mu       sync.Mutex
	inFlight map[models.TaskID]struct{}
}

// NewResumeTask builds the use case on its ports. The sink receives the events of the restarted agent, and related
// supplies the folders of the related projects the resumed agent may read.
func NewResumeTask(lifecycle *TaskLifecycle, worktrees outbound.Worktree, runtime outbound.AgentRuntime, launchSettings outbound.LaunchSettings, sink inbound.AgentEventSink, related *PrepareRelatedLaunch) *ResumeTask {
	return &ResumeTask{
		lifecycle:      lifecycle,
		worktrees:      worktrees,
		runtime:        runtime,
		launchSettings: launchSettings,
		sink:           sink,
		related:        related,
		inFlight:       make(map[models.TaskID]struct{}),
	}
}

// Execute resumes the task. It fails, changing nothing, when the task is missing, cannot resume in its status,
// its worktree is gone, the runtime cannot continue a session, or the agent does not start. A task whose resume
// fails stays stopped.
func (u *ResumeTask) Execute(ctx context.Context, id models.TaskID) error {
	if !u.begin(id) {
		task, err := u.lifecycle.Load(ctx, id)
		if err != nil {
			return err
		}
		return invalidState("reanudar", task.Status)
	}
	defer u.end(id)
	// The turn of the task is held from the first read to the end, so a result sync of the task never runs between them.
	release, err := u.lifecycle.turns.acquire(ctx, id)
	if err != nil {
		return err
	}
	defer release()

	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return err
	}
	if !task.Status.CanResume() {
		return invalidState("reanudar", task.Status)
	}
	task.Agent = u.lifecycle.EffectiveAgent(ctx, task)
	options, err := prepareResume(ctx, u.worktrees, u.runtime, u.launchSettings, u.related, task, u.lifecycle.EffectiveViewMode(ctx, task))
	if err != nil {
		return err
	}
	// The node worktree is live again from here, so the copy of its result from the last sync is released first: it no
	// longer describes the task once the agent changes the branch.
	if err := u.lifecycle.ReleaseNodeResults(ctx, task); err != nil {
		return err
	}
	if err := u.runtime.Start(onTaskNode(ctx, task), id, task.WorktreePath, true, options, u.sink); err != nil {
		return err
	}
	return u.lifecycle.Transition(ctx, id, models.StatusIdle, nil)
}

// begin marks the task as in flight; it reports false when another resume of the task already holds it.
func (u *ResumeTask) begin(id models.TaskID) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, busy := u.inFlight[id]; busy {
		return false
	}
	u.inFlight[id] = struct{}{}
	return true
}

// end releases the task so a later resume can run.
func (u *ResumeTask) end(id models.TaskID) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.inFlight, id)
}

// prepareResume checks that a task can resume its agent and returns the launch options of the resumed agent: its
// worktree exists, the runtime continues sessions, and the related folders the agent may read now are included.
// It starts nothing, so a caller can still back out before it stops a running agent.
func prepareResume(ctx context.Context, worktrees outbound.Worktree, runtime outbound.AgentRuntime, launchSettings outbound.LaunchSettings, related *PrepareRelatedLaunch, task models.Task, viewMode models.AgentViewMode) (models.LaunchOptions, error) {
	// The folder of a node task lives on its node: it is checked there, never on this PC.
	exists, err := worktrees.Exists(onTaskNode(ctx, task), task.WorktreePath)
	if err != nil {
		return models.LaunchOptions{}, err
	}
	if !exists {
		return models.LaunchOptions{}, werrors.WorktreeMissing(task.WorktreePath)
	}
	prepared, err := launchSettings.Prepare(ctx, task.WorktreePath, task.Agent)
	if err != nil {
		return models.LaunchOptions{}, err
	}
	if prepared.Runtime == nil {
		// There is no default agent. Say so, instead of a capability error about an agent that does not exist, and
		// before anything is stopped.
		return models.LaunchOptions{}, werrors.NoAgentChosen()
	}
	capabilities := runtime.RuntimeCapabilities(prepared.Runtime)
	if !capabilities.Resume {
		return models.LaunchOptions{}, werrors.Unsupported("el agente no permite reanudar la sesión anterior")
	}
	options := prepared.WithTaskLimits(task.Limits).RestrictedTo(capabilities)
	options.Interactive = viewMode == models.AgentViewModeTerminal
	// The prompt is not sent again on resume: the section about the related projects is only given on start.
	options.AddDirs = related.Execute(ctx, task.ID).AddDirs
	return options, nil
}
