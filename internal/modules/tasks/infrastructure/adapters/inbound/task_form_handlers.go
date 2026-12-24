//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/redact"
	"iworkflow/internal/core/web"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/pages"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// branchSlot is the id of the base branch select of the create dialog; a workspace change replaces it.
const branchSlot = "board-branch-slot"

// branches serves the base branch select of the create dialog for the workspace the user picked.
func (h *BoardHandlers) branches(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id := state.Scoped(branchSlot, scope)
	// The edit page loads its select in the background and keeps the value the task already has.
	slot := r.URL.Query().Get("slot")
	edit := slot == "edit"
	// The branch the user already has (stored, or picked before the list arrived) stays selected.
	selected := r.URL.Query().Get("base_branch")
	if edit {
		id = state.Scoped(state.EditBranchSlot, scope)
	}
	workspaceID := r.URL.Query().Get("workspace_id")
	// The first request lists what is known and returns at once; the select it renders asks for the same list with
	// refresh=1, which fetches the remotes first. The branch picked meanwhile is the last base_branch of the request.
	refresh := r.URL.Query().Get("refresh") == "1"
	if refresh {
		if values := r.URL.Query()["base_branch"]; len(values) > 0 {
			selected = values[len(values)-1]
		}
	}
	// An editable project of the create page has its own slot, and its select posts under its own base branch field.
	field := "base_branch"
	if slot == state.ProjectSlot {
		id = state.Scoped(state.ProjectBranchSlot(workspaceID), scope)
		field = state.ProjectBaseBranchField(workspaceID)
	}
	workspaces, err := h.workspaceOptions(ctx)
	if err != nil {
		web.Render(w, r, http.StatusOK, components.SlotFailed(id, err.Error()))
		return
	}
	if refresh && workspaceID != "" {
		// Best effort: a remote that cannot be reached leaves the branches already known listable.
		if err := h.uc.ListBranches.Refresh(ctx, workspaceID); err != nil {
			web.LogError(ctx, "could not refresh the remote branches", err)
		}
	}
	options, err := h.branchesOf(ctx, workspaceID)
	if err != nil {
		if edit {
			// The select is a form field: keep it with the stored branch so the save does not lose it.
			web.LogError(ctx, "could not list the branches of the edit page", err)
			choices := state.BranchChoices(nil, selected)
			web.Render(w, r, http.StatusOK, components.BranchSelectNotice(id, choices, selected, defaultBranchOf(workspaces, workspaceID), err.Error()))
			return
		}
		web.Render(w, r, http.StatusOK, components.SlotFailed(id, err.Error()))
		return
	}
	choices := state.BranchChoices(options, selected)
	// The create page names the base branch after its workspace ("Base branch of <name>"). The edit page passes an empty
	// name on purpose: an empty name yields the plain label, and the edit form has no workspace to name it after.
	var label string
	if edit {
		label = components.BaseBranchLabel(ctx, "")
	} else {
		label = components.BaseBranchLabel(ctx, state.WorkspaceName(workspaces, workspaceID))
	}
	defaultBranch := defaultBranchOf(workspaces, workspaceID)
	if refresh || workspaceID == "" {
		web.Render(w, r, http.StatusOK, components.BranchSelectOf(id, field, label, choices, selected, defaultBranch))
		return
	}
	query := r.URL.Query()
	query.Set("refresh", "1")
	web.Render(w, r, http.StatusOK, components.BranchSelectRefreshing(id, field, label, choices, selected, defaultBranch, "/board/tasks/branches?"+query.Encode()))
}

// createWorkspaces serves the workspace fields of the create page (workspace, base branch, related projects) once the
// workspaces are read. A failed read shows the error in their place.
func (h *BoardHandlers) createWorkspaces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	scope := state.SanitizeScope(query.Get("scope"))
	workspaces, err := h.workspaceOptions(ctx)
	if err != nil {
		web.Render(w, r, http.StatusOK, components.SlotFailed(state.Scoped(components.WorkspaceFieldsSlot, scope), err.Error()))
		return
	}
	workspaceID := query.Get("workspace_id")
	web.Render(w, r, http.StatusOK, components.WorkspaceFields(state.CreateForm{
		Scope:           scope,
		Workspaces:      workspaces,
		WorkspaceID:     workspaceID,
		BaseBranch:      query.Get("base_branch"),
		DefaultBranch:   defaultBranchOf(workspaces, workspaceID),
		RelatedProjects: state.RelatedProjectChoices(workspaces, workspaceID, query["related_project_id"]),
		Projects:        state.ProjectChoices(workspaces, workspaceID, query["project_id"]),
	}))
}

// runOnNotice serves the notice under the run-on selector for the node and the workspace the form names. The node is the
// run-on choice (empty for this PC); the workspace is the edit page's fixed one, or the create page's workspace select. A
// failed check is logged: the notice then shows without the warning, because the warning never blocks the form.
//
// The workspace is read from fixed_workspace_id first and workspace_id only when that is empty. The edit page sends the
// fixed one in its path and has no workspace select, so the two never both name a workspace; if a request carries both,
// the fixed workspace (the task's own) wins over the select's value.
func (h *BoardHandlers) runOnNotice(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	notice := state.RunOnNotice{
		Scope:          state.SanitizeScope(query.Get("scope")),
		FixedWorkspace: query.Get("fixed_workspace_id"),
		Remote:         query.Get(state.NodeField) != "",
	}
	workspaceID := notice.FixedWorkspace
	if workspaceID == "" {
		workspaceID = query.Get(state.WorkspaceField)
	}
	if notice.Remote && workspaceID != "" && h.uc.DirtyWorkspace != nil {
		dirty, err := h.uc.DirtyWorkspace.Execute(ctx, workspaceID)
		if err != nil {
			web.LogError(ctx, "could not read the local repository for the run-on notice", err)
		} else {
			notice.Dirty = dirty
		}
	}
	web.Render(w, r, http.StatusOK, components.RunOnNotice(notice))
}

// startTask starts a backlog task from its card. The list refreshes either way, because a failed start may have
// put the task back in backlog with its error; the failure is shown in the notice slot.
func (h *BoardHandlers) startTask(w http.ResponseWriter, r *http.Request) {
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, components.BoardNotice(scope, err.Error()))
		return
	}
	_, startErr := h.uc.Start.Start(r.Context(), id)
	web.Trigger(w, boardRefreshEvent)
	web.Render(w, r, http.StatusOK, components.BoardNotice(scope, actionText(r.Context(), startErr)))
}

// deleteTask deletes a backlog task from its card. The confirmation is asked by the card before the request.
func (h *BoardHandlers) deleteTask(w http.ResponseWriter, r *http.Request) {
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, components.BoardNotice(scope, err.Error()))
		return
	}
	deleteErr := h.uc.Delete.Execute(r.Context(), id)
	web.Trigger(w, boardRefreshEvent)
	web.Render(w, r, http.StatusOK, components.BoardNotice(scope, errorText(deleteErr)))
}

// editTab is the edit tab of a backlog task. A task that left backlog has no edit page any more.
func (h *BoardHandlers) editTab(ctx context.Context, rawID string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	form, editable, err := h.loadEdit(ctx, id)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	if !editable {
		return components.NotEditable()
	}
	form.Scope = newScope()
	return pages.TaskEditPage(form)
}

// updateTask saves the edit page of a backlog task. The form is validated before anything is changed, and a
// rejected form keeps the page and its typed values, with the error shown in place of the result.
func (h *BoardHandlers) updateTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, components.TaskEditResult(err.Error()))
		return
	}
	form, err := dto.ParseTaskForm(w, r)
	if err != nil {
		web.Render(w, r, http.StatusOK, components.TaskEditResult(boundaryText(ctx, err)))
		return
	}
	storedImageIDs, editable, err := h.loadStoredImageIDs(ctx, id)
	if err != nil {
		web.Render(w, r, http.StatusOK, components.TaskEditResult(err.Error()))
		return
	}
	if !editable {
		web.Render(w, r, http.StatusOK, components.NotEditable())
		return
	}
	input, err := form.ToUpdate(keptImages(storedImageIDs, form.RemoveIDs))
	if err != nil {
		web.Render(w, r, http.StatusOK, components.TaskEditResult(boundaryText(ctx, err)))
		return
	}
	_, err = h.uc.Update.Execute(ctx, id, input)
	if err != nil {
		web.Render(w, r, http.StatusOK, components.TaskEditResult(boundaryText(ctx, err)))
		return
	}
	web.Trigger(w, boardRefreshEvent)
	web.Render(w, r, http.StatusOK, components.TaskEditSaved())
}

// loadStoredImageIDs reads only what a save needs before validating the form: whether the task is still
// editable and the ids of its stored images. It must stay cheap: the save does not need the branch list or the
// agent catalog that the edit page shows, and those start git and agent processes.
func (h *BoardHandlers) loadStoredImageIDs(ctx context.Context, id models.TaskID) ([]string, bool, error) {
	task, err := h.uc.Get.Execute(ctx, id)
	if err != nil {
		return nil, false, fmt.Errorf("read the task: %w", err)
	}
	if !task.Status.CanEdit() {
		return nil, false, nil
	}
	stored, err := h.uc.ListAttachments.Execute(ctx, id)
	if err != nil {
		return nil, false, fmt.Errorf("list the images: %w", err)
	}
	ids := make([]string, 0, len(stored))
	for _, attachment := range stored {
		ids = append(ids, attachment.ID)
	}
	return ids, true, nil
}

// errProjectsUnavailable is returned by the edit page when no lister of the editable projects is wired.
var errProjectsUnavailable = errors.New("the editable projects of the task cannot be read")

// loadEdit reads what the edit page of a task shows. editable is false for a task that left backlog.
func (h *BoardHandlers) loadEdit(ctx context.Context, id models.TaskID) (state.EditForm, bool, error) {
	task, err := h.uc.Get.Execute(ctx, id)
	if err != nil {
		return state.EditForm{}, false, fmt.Errorf("read the task: %w", err)
	}
	if !task.Status.CanEdit() {
		return state.EditForm{}, false, nil
	}
	stored, err := h.uc.ListAttachments.Execute(ctx, id)
	if err != nil {
		return state.EditForm{}, false, fmt.Errorf("list the images: %w", err)
	}
	existing := make([]dto.TaskAttachmentDTO, 0, len(stored))
	for _, attachment := range stored {
		existing = append(existing, dto.TaskAttachmentFromDomain(id.String(), attachment))
	}
	workspaces, err := h.workspaceOptions(ctx)
	if err != nil {
		return state.EditForm{}, false, err
	}
	related, err := h.uc.ListRelatedProjects.Execute(ctx, id)
	if err != nil {
		return state.EditForm{}, false, fmt.Errorf("list the related projects: %w", err)
	}
	// A missing lister and a failing read are both errors, like the related projects above: showing the page without the
	// projects would let a save clear the stored ones.
	if h.uc.ListProjects == nil {
		return state.EditForm{}, false, errProjectsUnavailable
	}
	projects, err := h.uc.ListProjects.Execute(ctx, id)
	if err != nil {
		return state.EditForm{}, false, fmt.Errorf("list the projects: %w", err)
	}
	// The branch list is loaded by the page in the background (BranchSelectLazy): it must not delay the page.
	view := dto.TaskFromDomain(task, h.now())
	// The agent catalog starts agent processes: the page loads it in the background (AgentSectionLazy).
	agentState := state.AgentFormState{
		SelectedRuntime:  stringOrEmpty(task.Agent.Runtime),
		SelectedModel:    modelValue(task.Agent),
		SelectedThinking: stringPtrOrEmpty(task.Agent.Thinking),
		SelectedProfile:  stringPtrOrEmpty(task.Agent.Profile),
	}
	hasAgentOverrides := !task.Agent.IsZero()
	form := state.EditForm{
		TaskID:          id.String(),
		WorkspaceID:     task.WorkspaceID,
		Title:           view.Title,
		Prompt:          view.Prompt,
		Priority:        view.Priority,
		ViewMode:        string(task.ViewMode),
		BaseBranch:      view.BaseBranch,
		DefaultBranch:   defaultBranchOf(workspaces, task.WorkspaceID),
		MemoryLimit:     limitText(view.MemoryLimitMB),
		CPULimit:        limitText(view.CPUPercent),
		Agent:           agentState,
		ShowAdvanced:    view.MemoryLimitMB != nil || view.CPUPercent != nil || hasAgentOverrides || task.NodeID != "",
		Existing:        existing,
		RelatedProjects: state.RelatedProjectChoices(workspaces, task.WorkspaceID, workspaceIDs(related)),
		Projects:        state.WithProjectBranches(state.ProjectChoices(workspaces, task.WorkspaceID, projectWorkspaceIDs(projects)), projectBranches(projects)),
		BoardPath:       state.BoardPath(task.WorkspaceID),
		Node:            task.NodeID,
		Nodes:           h.nodeChoices(ctx, task.NodeID),
	}
	return form, true, nil
}

// agentSection serves the agent section of the edit page of a task once its catalog is read. A failed read keeps
// the stored choices, so the save does not lose them.
func (h *BoardHandlers) agentSection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	query := r.URL.Query()
	// The node the agents are offered for: the run-on selector sends it. An edit page that sends none keeps its task's node.
	node := query.Get(state.NodeField)
	choices := state.AgentFormState{
		SelectedRuntime:  query.Get("agent_runtime"),
		SelectedModel:    query.Get("agent_model"),
		SelectedThinking: query.Get("agent_thinking"),
		SelectedProfile:  query.Get("agent_profile"),
	}
	runtime := parseRuntimeOrNil(choices.SelectedRuntime)
	// Without a task id the create page asks, with the choices of its form; the edit page asks with its task.
	if rawID := query.Get("task_id"); rawID != "" {
		id, err := models.ParseTaskID(rawID)
		if err != nil {
			web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
			return
		}
		task, err := h.uc.Get.Execute(ctx, id)
		if err != nil {
			web.Render(w, r, http.StatusOK, shared.ErrorText(fmt.Errorf("read the task: %w", err).Error()))
			return
		}
		runtime = task.Agent.Runtime
		if !query.Has(state.NodeField) {
			node = task.NodeID
		}
		choices = state.AgentFormState{
			SelectedRuntime:  stringOrEmpty(task.Agent.Runtime),
			SelectedModel:    modelValue(task.Agent),
			SelectedThinking: stringPtrOrEmpty(task.Agent.Thinking),
			SelectedProfile:  stringPtrOrEmpty(task.Agent.Profile),
		}
	}
	catalog, catalogErr := h.agentCatalog(ctx, runtime)
	if catalogErr != nil {
		web.LogError(ctx, "could not read the agent catalog of the lazy agent section", catalogErr)
	}
	if node != "" {
		catalog.Runtimes = h.nodeRuntimes(ctx, node, catalog.Runtimes)
	}
	choices.Catalog = catalog
	web.Render(w, r, http.StatusOK, components.AgentSection(scope, choices))
}

// nodeRuntimes keeps the runtimes the chosen irelay node can run. A node that cannot be asked keeps none: the form shows
// no agent for it, and the failure is logged.
func (h *BoardHandlers) nodeRuntimes(ctx context.Context, node string, runtimes []string) []string {
	if h.uc.NodeRuntimes == nil {
		return nil
	}
	kept, err := h.uc.NodeRuntimes.Filter(ctx, node, runtimes)
	if err != nil {
		slog.WarnContext(ctx, "could not read the agents of the irelay node for the task form; the form offers none", "error", err)
		return nil
	}
	return kept
}

// workspaceIDs are the ids of the workspaces, in their order.
func workspaceIDs(workspaces []models.WorkspaceRef) []string {
	ids := make([]string, 0, len(workspaces))
	for _, workspace := range workspaces {
		ids = append(ids, workspace.ID)
	}
	return ids
}

// projectWorkspaceIDs are the workspace ids of the editable projects of a task.
func projectWorkspaceIDs(projects []models.TaskProject) []string {
	ids := make([]string, 0, len(projects))
	for _, project := range projects {
		ids = append(ids, project.WorkspaceID)
	}
	return ids
}

// projectBranches is the stored base branch of each editable project, by workspace id.
func projectBranches(projects []models.TaskProject) map[string]string {
	branches := make(map[string]string, len(projects))
	for _, project := range projects {
		branches[project.WorkspaceID] = project.BaseBranch
	}
	return branches
}

// keptImages counts the stored images that a save keeps: the ones not marked for removal.
func keptImages(existing []string, removed []string) int {
	kept := 0
	for _, attachmentID := range existing {
		if !contains(removed, attachmentID) {
			kept++
		}
	}
	return kept
}

// contains reports whether value is one of list.
func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// limitText is the form text of an optional limit: empty when the task uses the default.
func limitText(limit *uint32) string {
	if limit == nil {
		return ""
	}
	return strconv.FormatUint(uint64(*limit), 10)
}

// nodeChoices are the choices of the run-on selector. The selector is shown only when a node is enabled or the task
// names one: the enabled nodes, and the node the task names when that one is no longer enabled, marked unavailable, so
// the selector never shows this PC for a task that names another node while still letting the user move it there. A
// failed read offers none, and the save then refuses the node it keeps; the failure is logged as a warning.
func (h *BoardHandlers) nodeChoices(ctx context.Context, stored string) []state.NodeChoice {
	if h.uc.NodeCatalog == nil {
		return nil
	}
	options, err := h.uc.NodeCatalog.Enabled(ctx)
	if err != nil {
		slog.Warn("could not read the irelay nodes for the task form; the selector offers none", "error", err)
		return nil
	}
	if len(options) == 0 && stored == "" {
		return nil
	}
	choices := make([]state.NodeChoice, 0, len(options)+1)
	listed := false
	for _, option := range options {
		choices = append(choices, state.NodeChoice{ID: option.ID, Name: option.Name})
		listed = listed || option.ID == stored
	}
	if stored != "" && !listed {
		choices = append(choices, state.NodeChoice{ID: stored, Name: stored, Unavailable: true})
	}
	return choices
}

// boundaryText is the message of a refused form in the language of the request. A form error carries its
// translations; any other error (a domain rule, whose text is the Spanish one of the Rust version) shows as is.
func boundaryText(ctx context.Context, err error) string {
	if errors.Is(err, werrors.ErrInvalidNode) {
		return dto.NodeUnavailable().Text(ctx)
	}
	var formErr *dto.FormError
	if errors.As(err, &formErr) {
		return formErr.Text(ctx)
	}
	return err.Error()
}

// errorText is the message of an error, or empty when there is none.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// actionText is the message of a failed action in the language of the request. A refused start on an irelay node has its
// translations (dto.NodeLaunchRefusal); any other error shows its own text, as errorText does. The generic not-ready text
// hides the cause of the refusal from the user, so the cause is logged here, with the credentials of its remote removed.
// Merge and discard both reach the page through this function.
func actionText(ctx context.Context, err error) string {
	if refusal := dto.NodeLaunchRefusal(err); refusal != nil {
		if dto.ReplacesNodeCause(err) {
			slog.WarnContext(ctx, "a node that is not ready refused the action; the user sees the generic text", "cause", redact.RemoteText(err.Error()))
		}
		return refusal.Text(ctx)
	}
	return errorText(err)
}

func (h *BoardHandlers) agentCatalog(ctx context.Context, runtime *models.RuntimeID) (outbound.AgentCatalogInfo, error) {
	if h.uc.AgentCatalog == nil {
		return outbound.AgentCatalogInfo{}, nil
	}
	rt := ""
	if runtime != nil {
		rt = runtime.String()
	}
	info, err := h.uc.AgentCatalog.CatalogForRuntime(ctx, rt)
	if err != nil {
		return outbound.AgentCatalogInfo{}, fmt.Errorf("read agent catalog: %w", err)
	}
	return info, nil
}

func stringOrEmpty(r *models.RuntimeID) string {
	if r == nil {
		return ""
	}
	return r.String()
}

func stringPtrOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func modelValue(agent models.TaskAgentOptions) string {
	if agent.ModelID == nil {
		return ""
	}
	if agent.ModelProvider != nil && *agent.ModelProvider != "" {
		return *agent.ModelProvider + "/" + *agent.ModelID
	}
	return *agent.ModelID
}

func parseRuntimeOrNil(raw string) *models.RuntimeID {
	if raw == "" {
		return nil
	}
	id, err := models.ParseRuntimeID(raw)
	if err != nil {
		return nil
	}
	return &id
}
