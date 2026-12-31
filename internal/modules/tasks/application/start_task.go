//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// StartTask launches a backlog task: it claims the task, creates its worktree, starts the agent and sends it
// the initial prompt. When the agent cannot start, or the prompt cannot be sent, the task ends in failed and its
// worktree is kept. The claim moves the task out of backlog atomically, so two concurrent starts never both run it.
// When the worktree cannot be created, the claim is reverted and the creation error is returned.
type StartTask struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
	// remote gives the worktree hosts of the irelay nodes. Nil, the default, refuses every remote task.
	remote outbound.RemoteWorktrees
	// bundler and transfer pack and send the base of a remote task to its node. Nil, the default, refuses the start.
	bundler  outbound.NodeBundler
	transfer outbound.NodeTransfer
	// nodeAgents says which agents run on a node. It is an explicit port, not a capability of the runtime, so a runtime
	// that hides it does not refuse every node task. Nil refuses every remote task.
	nodeAgents     outbound.NodeAgents
	nodePrograms   outbound.NodePrograms
	runtime        outbound.AgentRuntime
	launchSettings outbound.LaunchSettings
	sink           inbound.AgentEventSink
	attachments    outbound.TaskAttachmentRepository
	storage        outbound.AttachmentStorage
	related        *PrepareRelatedLaunch
	newUUID        UUIDGenerator
	clock          Clock
	// hooks are the optional lifecycle hooks around the start. Nil runs none.
	hooks outbound.LifecycleHooks
	// sessions marks the session pending before the agent starts. Optional: nil marks none.
	sessions outbound.TaskAgentSessions
}

var _ inbound.StartTaskUseCase = (*StartTask)(nil)

// NewStartTask builds the use case on its ports. The sink receives the events of the started agent.
func NewStartTask(
	lifecycle *TaskLifecycle,
	worktrees outbound.Worktree,
	runtime outbound.AgentRuntime,
	launchSettings outbound.LaunchSettings,
	sink inbound.AgentEventSink,
	attachments outbound.TaskAttachmentRepository,
	storage outbound.AttachmentStorage,
	related *PrepareRelatedLaunch,
	newUUID UUIDGenerator,
	clock Clock,
) *StartTask {
	return &StartTask{
		lifecycle:      lifecycle,
		worktrees:      worktrees,
		runtime:        runtime,
		launchSettings: launchSettings,
		sink:           sink,
		attachments:    attachments,
		storage:        storage,
		related:        related,
		newUUID:        newUUID,
		clock:          clock,
	}
}

// SetAgentSessions makes the start mark the session of its task pending before the agent starts, so the btw questions
// never fork a session of an earlier run.
func (u *StartTask) SetAgentSessions(sessions outbound.TaskAgentSessions) {
	u.sessions = sessions
}

// SetLifecycleHooks sets the hooks run before and after the start. Nil, the default, runs none.
func (u *StartTask) SetLifecycleHooks(hooks outbound.LifecycleHooks) {
	u.hooks = hooks
}

// SetRemoteWorktrees sets the worktree hosts of the irelay nodes a task may run on. Nil, the default, refuses every
// remote task.
func (u *StartTask) SetRemoteWorktrees(remote outbound.RemoteWorktrees) {
	u.remote = remote
}

// SetNodeTransfer sets what a remote task needs before its worktree exists on the node: the bundler that packs the
// committed base on this PC and the transfer that sends it. Nil, the default, refuses to start any remote task.
func (u *StartTask) SetNodeTransfer(bundler outbound.NodeBundler, transfer outbound.NodeTransfer) {
	u.bundler = bundler
	u.transfer = transfer
}

// SetNodePrograms sets the probe that asks a node which agent programs it can run, before the claim of a remote task.
func (u *StartTask) SetNodePrograms(programs outbound.NodePrograms) {
	u.nodePrograms = programs
}

// SetNodeAgents sets the port that tells, before any claim, whether the agent of a runtime can run on an irelay node. Nil, the
// default, refuses every remote task: the composition must wire it.
func (u *StartTask) SetNodeAgents(agents outbound.NodeAgents) {
	u.nodeAgents = agents
}

// Start implements StartTaskUseCase: the create use case and the graph trigger start tasks through it.
func (u *StartTask) Start(ctx context.Context, id models.TaskID) (models.Task, error) {
	return u.Execute(ctx, id)
}

// Execute starts the task and returns it. It fails, changing nothing, when the task is missing, is not in backlog,
// its workspace is gone, another start claimed it first, or the worktree cannot be created. A failure after the
// claim while the agent starts or the prompt is sent is not returned: the task ends in failed, and so does the result.
func (u *StartTask) Execute(ctx context.Context, id models.TaskID) (models.Task, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return models.Task{}, err
	}
	if !task.Status.CanStart() {
		return models.Task{}, invalidState("iniciar", task.Status)
	}
	// A task that runs on an irelay node is never run on this PC instead. Its node host is resolved here, before the
	// claim: a node that cannot run it refuses the start with nothing claimed, so the task stays in backlog with no
	// worktree. The worktree calls of an accepted remote task then run on that host (see createWorktrees).
	if task.IsRemote() {
		if _, err := outbound.ResolveNodeWorktree(u.remote, task.NodeID); err != nil {
			return models.Task{}, err
		}
		if err := u.checkNodeLaunch(ctx, task); err != nil {
			return models.Task{}, err
		}
	}
	workspace, err := u.lifecycle.Workspace(ctx, task.WorkspaceID)
	if err != nil {
		return models.Task{}, err
	}

	unique, err := u.newUUID()
	if err != nil {
		return models.Task{}, err
	}
	branch := models.BranchName(task.Title, unique)
	worktreePath := u.worktrees.WorktreePath(
		models.WorkspaceDirName(workspace.Name, workspace.ID),
		models.WorktreeDirName(task.Title, unique),
	)
	// The branch chosen when the task was created wins; without one, the base branch of the workspace.
	baseBranch := task.BaseBranch
	if strings.TrimSpace(baseBranch) == "" {
		baseBranch = workspace.BaseBranch
	}

	// The claim applies only while the task has the node it was loaded with: a node changed since the load refuses it.
	claimed, err := u.lifecycle.Repository().ClaimForStart(ctx, id, task.NodeID, branch, worktreePath, baseBranch)
	if err != nil {
		return models.Task{}, err
	}
	if !claimed {
		return models.Task{}, u.lifecycle.Conflict(ctx, id, "iniciar")
	}
	// The claim is made: from here the start runs to its end, detached from the request. A client that disconnects
	// mid-start (a reload, a closed dialog) must not kill a pre hook half way (an index build, say) nor leave the claimed
	// task in starting. The hooks are still bounded by their own timeouts.
	ctx = context.WithoutCancel(ctx)
	task.Branch, task.WorktreePath, task.BaseBranch = branch, worktreePath, baseBranch
	// The claim left the task starting; the hooks see the task in that status.
	task.Status = models.StatusStarting

	// Each repository of the task gets its worktree on the task branch. For a multi-project task the worktree path is the
	// container, and the repositories live inside it; the others are plain single-project worktrees.
	repos, container, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return models.Task{}, u.abandonClaim(ctx, id, err)
	}
	if err = u.createWorktrees(ctx, task, repos, container); err != nil {
		return models.Task{}, u.abandonClaim(ctx, id, err)
	}
	projectsSection := ""
	if container {
		projectsSection = models.EditableProjectsPrompt(editableProjects(repos, task.Branch))
	}

	// The pre hooks run in the worktree, before the status changes and the agent starts. A failure keeps the worktree
	// and ends the task in failed, as a failed launch does; no agent is started. The start waits for them to finish
	// (each is bounded by its own timeout).
	preReport, preErr := runLifecycleHooks(ctx, u.hooks, models.HookRequest{
		Event:         models.HookEventStart,
		Phase:         models.HookPhasePre,
		Task:          task,
		WorkspacePath: workspace.Path,
	})
	logHookWarnings(id, preReport)
	if preErr != nil {
		message := "un hook previo al inicio falló: " + preErr.Error()
		// The request may be cancelled mid-hook. The transition is detached from it, so the claimed task is never left
		// in starting: a cancelled request still gets the failed task back, as any failed launch does.
		if err = u.lifecycle.Transition(context.WithoutCancel(ctx), id, models.StatusFailed, &message); err != nil {
			return models.Task{}, err
		}
		task.Status = models.StatusFailed
		task.Error = &message
		return task, nil
	}

	if err = u.lifecycle.NotifyStatus(ctx, id, models.StatusStarting, nil); err != nil {
		// Intentional improvement over Rust: the claimed task is marked failed, best effort, instead of being left
		// claimed with no agent. The worktree is kept, as for a failed launch.
		message := err.Error()
		if transitionErr := u.lifecycle.Transition(ctx, id, models.StatusFailed, &message); transitionErr != nil {
			slog.Warn("could not mark the task failed after its starting status failed", "task_id", id.String(), "transition_error", transitionErr, "notify_error", err)
		}
		return models.Task{}, err
	}
	task.Status = models.StatusStarting
	task.UpdatedAt = u.clock()

	if err = u.launch(ctx, task, projectsSection); err != nil {
		message := err.Error()
		// The request may be cancelled mid-launch. The cleanup is detached from it, as the pre start hook path is, so the
		// agent is stopped and the claimed task ends in failed instead of being left in starting.
		cleanup := context.WithoutCancel(ctx)
		if u.runtime.IsRunning(cleanup, id) {
			if stopErr := u.runtime.Stop(cleanup, id); stopErr != nil {
				slog.Warn("could not stop the agent after its launch failed", "task_id", id.String(), "stop_error", stopErr)
			}
		}
		if err = u.lifecycle.Transition(cleanup, id, models.StatusFailed, &message); err != nil {
			return models.Task{}, err
		}
		task.Status = models.StatusFailed
		task.Error = &message
		return task, nil
	}
	// The post hooks run only after a successful launch; the agent is running and the prompt was sent.
	runPostLifecycleHooks(ctx, u.hooks, models.HookEventStart, task, workspace.Path)
	return task, nil
}

// checkNodeLaunch refuses, before anything is claimed, a remote task the node cannot run: an agent in chat (the nodes run
// their agents in their terminal UI only), images (files of this PC), a multi-project task and related projects (their
// folders are on this PC), and an agent the nodes cannot run. Each refusal leaves the task in backlog, with no worktree
// created on the node, and nothing is sent to it.
func (u *StartTask) checkNodeLaunch(ctx context.Context, task models.Task) error {
	if u.lifecycle.EffectiveViewMode(ctx, task) != models.AgentViewModeTerminal {
		return werrors.NodeChatUnsupported()
	}
	stored, err := u.attachments.ListByTask(ctx, task.ID)
	if err != nil {
		return err
	}
	if len(stored) > 0 {
		return werrors.NodeImagesUnsupported()
	}
	_, container, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return err
	}
	if container {
		return werrors.NodeProjectsUnsupported()
	}
	related, err := u.related.HasRelated(ctx, task.ID)
	if err != nil {
		return err
	}
	if related {
		return werrors.NodeRelatedUnsupported()
	}
	return u.checkNodeAgent(ctx, task)
}

// errNodeAgentsNotWired means the composition did not wire the node agents port, so no remote task can be checked. It is
// returned before any claim: a missing wiring fails the start loudly instead of refusing every node task as unsupported.
var errNodeAgentsNotWired = errors.New("este PC no tiene conectado el puerto NodeAgents: no puede saber qué agentes corren en un nodo")

// errNodeProgramsNotWired is the NodePrograms counterpart of errNodeAgentsNotWired: a remote task is not started on a node
// whose programs cannot be asked.
var errNodeProgramsNotWired = errors.New("este PC no tiene conectado el puerto NodePrograms: no puede saber qué programas tiene un nodo")

// claudeNodeProgram is the program of the one agent a node that predates the capability route runs. Such a node is trusted
// for it alone; any other agent is refused there, because its programs are unknown.
const claudeNodeProgram = "claude"

// checkNodeAgent refuses an agent the node cannot run, before the claim. The agent must be one a node can run in its terminal
// UI, and the node must have its program: the node is asked for its programs, and a node that predates the capability
// route is trusted for Claude Code only. A task with no agent chosen has none to run on a node either.
func (u *StartTask) checkNodeAgent(ctx context.Context, task models.Task) error {
	runtime := u.lifecycle.EffectiveAgent(ctx, task).Runtime
	if runtime == nil {
		return werrors.NoAgentChosen()
	}
	if u.nodeAgents == nil {
		return errNodeAgentsNotWired
	}
	program, runs := u.nodeAgents.NodeProgram(*runtime)
	if !runs {
		return werrors.NodeAgentUnsupported()
	}
	if u.nodePrograms == nil {
		return errNodeProgramsNotWired
	}
	programs, err := u.nodePrograms.Programs(ctx, task.NodeID)
	if err != nil {
		return err
	}
	return nodeProgramRefusal(program, programs)
}

// onTaskNode returns ctx carrying the node the task runs on, so the runtime launches its agent there. A local task keeps
// ctx as it is.
func onTaskNode(ctx context.Context, task models.Task) context.Context {
	if task.IsRemote() {
		return outbound.WithWorktreeNode(ctx, task.NodeID)
	}
	return ctx
}

// createWorktrees creates the worktree of each repository on the task branch, in order. When one fails, the worktrees
// already created are removed with the branch, and so is the container of a multi-project task (its folder may exist
// already). The creation error is returned.
func (u *StartTask) createWorktrees(ctx context.Context, task models.Task, repos []TaskRepo, container bool) error {
	// The base branch is checked on this PC, whichever node runs the task: the node has no branch route and the bundle is
	// built from this repository. This context carries no node, so the call is never routed to one.
	if err := ensureBaseBranches(ctx, u.worktrees, repos); err != nil {
		return err
	}
	bases, cleanup, err := u.transferBases(ctx, task, repos)
	defer cleanup()
	if err != nil {
		return err
	}
	// The worktree calls run on the node of the task: this PC for a local task, its node host otherwise (see the router).
	ctx = outbound.WithWorktreeNode(ctx, task.NodeID)
	created := make([]TaskRepo, 0, len(repos))
	for _, repo := range repos {
		createCtx := ctx
		if ref := bases[repo.RepoPath]; ref != "" {
			createCtx = outbound.WithNodeBase(ctx, ref)
		}
		if err := u.worktrees.Create(createCtx, repo.RepoPath, repo.BaseBranch, task.Branch, repo.WorktreePath); err != nil {
			u.rollbackWorktrees(ctx, task, created, container)
			return err
		}
		created = append(created, repo)
	}
	return nil
}

// transferBases packs the committed base of each repository of a remote task and sends it to the node, so the node can
// branch from it. It returns the ref the node stored for each repository path, and the cleanup of the bundle files, which
// the caller runs on every path. A local task has nothing to send. Only commits travel: a failure here leaves nothing
// created on the node, so the start fails with the task still in backlog. The bundle is always full: the master does
// not yet know which commits a node already holds.
func (u *StartTask) transferBases(ctx context.Context, task models.Task, repos []TaskRepo) (map[string]string, func(), error) {
	noCleanup := func() {}
	if !task.IsRemote() {
		return nil, noCleanup, nil
	}
	if u.bundler == nil || u.transfer == nil {
		return nil, noCleanup, fmt.Errorf("%w: %w", werrors.ErrNodeNotReady, werrors.NodeBaseNotSendable())
	}
	dir, err := os.MkdirTemp("", "iwf-relay-base-")
	if err != nil {
		return nil, noCleanup, fmt.Errorf("preparar la carpeta del paquete de la base: %w", err)
	}
	cleanup := func() {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			slog.Warn("could not remove the base bundles of a start", "task_id", task.ID.String(), "path", dir, "error", removeErr)
		}
	}
	bases := make(map[string]string, len(repos))
	for index, repo := range repos {
		repoDir := filepath.Join(dir, strconv.Itoa(index))
		if err := os.Mkdir(repoDir, 0o700); err != nil {
			return nil, cleanup, fmt.Errorf("preparar la carpeta del paquete de %s: %w", repo.RepoPath, err)
		}
		prepared, err := PrepareNodeBase(ctx, u.bundler, repo, nil, repoDir)
		if err != nil {
			return nil, cleanup, fmt.Errorf("empaquetar la base %q de %s: %w", repo.BaseBranch, repo.RepoPath, err)
		}
		ref, err := u.transfer.TransferBase(ctx, task.NodeID, outbound.NodeRepoKey(repo.RepoPath), prepared.BundlePath, prepared.Tip)
		if err != nil {
			return nil, cleanup, fmt.Errorf("enviar la base de %s al nodo: %w", repo.RepoPath, err)
		}
		bases[repo.RepoPath] = ref
	}
	return bases, cleanup, nil
}

// rollbackWorktrees removes what createWorktrees made. It is best effort: the start already failed and its error is the
// one returned. It runs detached from the request, so a cancelled request still gets its worktrees removed.
func (u *StartTask) rollbackWorktrees(ctx context.Context, task models.Task, created []TaskRepo, container bool) {
	ctx = context.WithoutCancel(ctx)
	for _, repo := range created {
		if err := u.worktrees.Remove(ctx, repo.RepoPath, repo.WorktreePath, task.Branch); err != nil {
			slog.Warn("could not remove a worktree of a failed start", "task_id", task.ID.String(), "path", repo.WorktreePath, "error", err)
		}
	}
	if !container {
		return
	}
	if err := u.worktrees.RemoveContainer(ctx, task.WorktreePath); err != nil {
		slog.Warn("could not remove the container of a failed start", "task_id", task.ID.String(), "path", task.WorktreePath, "error", err)
	}
}

// abandonClaim gives back a task whose worktree could not be created, so it can be started again, and returns
// the creation error. When the revert fails too, the task is marked failed with the creation error instead.
func (u *StartTask) abandonClaim(ctx context.Context, id models.TaskID, createErr error) error {
	// The boolean of the revert is ignored on purpose: Rust (start_task.rs) also notifies backlog when it is false.
	if _, err := u.lifecycle.Repository().RevertStartClaim(ctx, id); err != nil {
		slog.Warn("could not revert the start claim; the task is marked failed", "task_id", id.String(), "revert_error", err, "create_error", createErr)
		message := createErr.Error()
		if transitionErr := u.lifecycle.Transition(ctx, id, models.StatusFailed, &message); transitionErr != nil {
			slog.Warn("could not mark the task failed after its worktree failed", "task_id", id.String(), "transition_error", transitionErr)
		}
		return createErr
	}
	// Intentional improvement over Rust: the creation error is the one the caller needs, so a failed backlog notice is
	// only logged.
	if err := u.lifecycle.NotifyStatus(ctx, id, models.StatusBacklog, nil); err != nil {
		slog.Warn("could not notify the backlog status after the start claim was reverted", "task_id", id.String(), "notify_error", err, "create_error", createErr)
	}
	return createErr
}

// launch prepares the launch options, starts the agent in the worktree and sends it the initial prompt. The attachments
// are read before the agent starts, so a missing file never leaves a running agent without its prompt. The projects of
// a multi-project task (projectsSection, empty otherwise) follow the prompt, then the related projects of the task are
// described and allowed as folders of the agent. The files that are not images are named after them, with their
// absolute paths; their folder is among the folders of the agent (see the launch context).
func (u *StartTask) launch(ctx context.Context, task models.Task, projectsSection string) error {
	ctx = onTaskNode(ctx, task)
	agent := u.lifecycle.EffectiveAgent(ctx, task)
	prepared, err := u.launchSettings.Prepare(ctx, task.WorktreePath, agent)
	if err != nil {
		return err
	}
	capabilities := u.runtime.RuntimeCapabilities(prepared.Runtime)
	options := prepared.WithTaskLimits(task.Limits).RestrictedTo(capabilities)
	options.Interactive = u.lifecycle.EffectiveViewMode(ctx, task) == models.AgentViewModeTerminal
	images, files, err := u.loadAttachments(ctx, task.ID)
	if err != nil {
		return err
	}
	// The related projects of a remote task are folders of this PC, which its node does not hold: they are not sent.
	var related RelatedLaunch
	if !task.IsRemote() {
		related = u.related.Execute(ctx, task.ID)
	}
	// The folders of the agent come from the launch context: the related projects, then the folder of the attachments
	// when a file is not an image (see PrepareRelatedLaunch).
	options.AddDirs = related.AddDirs
	if err = u.lifecycle.sessionBook.markPending(ctx, u.sessions, task.ID, u.clock()); err != nil {
		return err
	}
	if err = u.runtime.Start(ctx, task.ID, task.WorktreePath, false, options, u.sink); err != nil {
		return err
	}
	u.lifecycle.PinAgent(ctx, task, agent)
	prompt := models.AppendPromptSection(models.AppendPromptSection(task.Prompt, projectsSection), related.PromptSection)
	prompt = models.AppendPromptSection(prompt, models.AttachedFilesPrompt(files))
	return u.runtime.Send(ctx, task.ID, models.PromptCommand{Message: prompt, Images: images})
}

// loadAttachments splits the attachments of the task for the first prompt. An image is read from the storage and sent
// as image content. Any other file is named in the prompt with the absolute path it has on this PC, and is read only to
// check that it is still there. A file that cannot be read or located aborts the start.
func (u *StartTask) loadAttachments(ctx context.Context, taskID models.TaskID) ([]models.ImageAttachment, []models.AttachedFile, error) {
	stored, err := u.attachments.ListByTask(ctx, taskID)
	if err != nil {
		return nil, nil, err
	}
	images := make([]models.ImageAttachment, 0, len(stored))
	var files []models.AttachedFile
	for _, attachment := range stored {
		if !models.IsAllowedImageMimeType(attachment.MimeType) {
			if _, readErr := u.storage.ReadBytes(ctx, attachment.Path); readErr != nil {
				return nil, nil, werrors.Storage(fmt.Sprintf("no se pudo leer el archivo adjunto %s: %s", attachment.Name, readErr.Error()))
			}
			absolute, pathErr := u.storage.AbsolutePath(attachment.Path)
			if pathErr != nil {
				return nil, nil, werrors.Storage(fmt.Sprintf("no se pudo localizar el adjunto %s: %s", attachment.Name, pathErr.Error()))
			}
			files = append(files, models.AttachedFile{Name: attachment.Name, Path: absolute})
			continue
		}
		data, readErr := u.storage.Read(ctx, attachment.Path)
		if readErr != nil {
			return nil, nil, werrors.Storage(fmt.Sprintf("no se pudo leer la imagen adjunta %s: %s", attachment.Name, readErr.Error()))
		}
		images = append(images, models.ImageAttachment{Name: attachment.Name, MimeType: attachment.MimeType, Data: data})
	}
	return images, files, nil
}

// ensureBaseBranches checks that the base branch of every repository exists, local or remote-tracking, before any
// worktree is created, so a missing branch in one project fails the start with its name and leaves nothing to undo.
func ensureBaseBranches(ctx context.Context, worktrees outbound.Worktree, repos []TaskRepo) error {
	for _, repo := range repos {
		exists, err := worktrees.BranchExists(ctx, repo.RepoPath, repo.BaseBranch)
		if err != nil {
			return err
		}
		if !exists {
			return werrors.Git(fmt.Sprintf("la rama base %q no existe en %s", repo.BaseBranch, repo.RepoPath))
		}
	}
	return nil
}
