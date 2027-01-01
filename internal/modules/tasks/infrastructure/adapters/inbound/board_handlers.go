//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/pages"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Dock route names of the board. The shell opens them by path; a module link can reuse them by name.
const (
	BoardRouteName            = "board"
	BoardWorkspaceRouteName   = "board_workspace"
	TaskEditRouteName         = "task_edit"
	TaskNewRouteName          = "task_new"
	TaskNewWorkspaceRouteName = "task_new_workspace"
	TaskNewLinkedRouteName    = "task_new_linked"
	// The create tab opened from another screen: the origin is part of the path and the create returns there.
	TaskNewFromRouteName          = "task_new_from"
	TaskNewWorkspaceFromRouteName = "task_new_workspace_from"
)

// boardRefreshEvent is the htmx event the list refreshes on after a create (see BoardList).
const boardRefreshEvent = "board:refresh"

// BoardUseCases are what the board reads and changes. The workspaces come through the outbound lookup, so the
// presentation never reaches another module.
type BoardUseCases struct {
	List            *application.ListTasks
	ListDone        *application.ListDoneTasks
	Get             *application.GetTask
	CreateLinked    *application.CreateLinkedTask
	Update          *application.UpdateTask
	Start           *application.StartTask
	Delete          *application.DeleteTask
	ListAttachments *application.ListTaskAttachments
	ListBranches    *application.ListWorkspaceBranches
	// ListRelatedProjects reads the workspaces a task relates to, so the edit page marks them.
	ListRelatedProjects *application.ListTaskRelatedProjects
	// ListProjects reads the editable projects of a task, so the edit page shows them with their base branch.
	ListProjects    *application.ListTaskProjects
	Workspaces      outbound.WorkspaceLookup
	GetGraph        *application.GetTaskGraph
	SetPosition     *application.SetTaskPosition
	DetachFromGraph *application.DetachTaskFromGraph
	AgentCatalog    outbound.AgentCatalogPort
	// NodeCatalog lists the irelay nodes of the run-on selector. Optional: nil shows no selector.
	NodeCatalog outbound.NodeCatalog
	// NodeRuntimes narrows the agents the form offers to the ones a chosen irelay node can run. Optional: nil offers no agent
	// for a node, so a node is never offered agents it cannot run.
	NodeRuntimes *application.NodeRuntimes
	// DirtyWorkspace tells whether the local repository of a workspace has uncommitted changes, for the run-on notice.
	// Optional: nil shows no warning.
	DirtyWorkspace *application.WorkspaceDirty
	// SidebarArranger groups the workspaces of the sidebar. Optional: nil keeps the flat list.
	SidebarArranger outbound.SidebarArranger
	// RunningRuntimes tells the agent that executes a task. Optional: nil shows only the agent stored in the task.
	RunningRuntimes outbound.RunningRuntimeLocator
}

// BoardHandlers serves the board tabs and their htmx requests. Every htmx response is a 200: htmx 2 does
// not swap error statuses, so a domain error is rendered as the fragment itself.
type BoardHandlers struct {
	uc  BoardUseCases
	now func() time.Time
}

// NewBoardHandlers builds the handlers over the use cases. now is the clock the stages are read at.
func NewBoardHandlers(uc BoardUseCases, now func() time.Time) *BoardHandlers {
	return &BoardHandlers{uc: uc, now: now}
}

// Tabs returns the dock routes of the board: the home address and the board of one workspace.
func (h *BoardHandlers) Tabs() []dock.Route {
	return []dock.Route{
		{
			Name:    BoardRouteName,
			Pattern: "/",
			Icon:    "▦",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.BoardTitle(ctx, "")
			},
			Render: func(ctx context.Context, _ dock.Params) templ.Component {
				return h.dashboardTab(ctx)
			},
		},
		{
			Name:    TaskEditRouteName,
			Pattern: "/tasks/{id}/edit",
			Icon:    "●",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.EditTitle(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.editTab(ctx, params["id"])
			},
		},
		{
			Name:    TaskNewRouteName,
			Pattern: "/board/new",
			Icon:    "+",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.CreateTitle(ctx)
			},
			Render: func(ctx context.Context, _ dock.Params) templ.Component {
				return h.createTab(ctx, "", "", "", "")
			},
		},
		{
			Name:    TaskNewFromRouteName,
			Pattern: "/board/new/from/{origin}",
			Icon:    "+",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.CreateTitle(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.createTab(ctx, "", "", "", params["origin"])
			},
		},
		{
			Name:    TaskNewWorkspaceFromRouteName,
			Pattern: "/board/{id}/new/from/{origin}",
			Icon:    "+",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.CreateTitle(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.createTab(ctx, params["id"], "", "", params["origin"])
			},
		},
		{
			Name:    TaskNewWorkspaceRouteName,
			Pattern: "/board/{id}/new",
			Icon:    "+",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.CreateTitle(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.createTab(ctx, params["id"], "", "", "")
			},
		},
		{
			Name:    TaskNewLinkedRouteName,
			Pattern: "/board/{id}/new/{kind}/{anchor}",
			Icon:    "+",
			Title: func(ctx context.Context, _ dock.Params) string {
				return components.CreateTitle(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.createTab(ctx, params["id"], params["kind"], params["anchor"], "")
			},
		},
		{
			Name:    BoardWorkspaceRouteName,
			Pattern: "/board/{id}",
			Icon:    "▦",
			Title: func(ctx context.Context, params dock.Params) string {
				return h.title(ctx, params["id"])
			},
			Color: func(ctx context.Context, params dock.Params) string {
				return h.color(ctx, params["id"])
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return h.boardTab(ctx, params["id"])
			},
		},
	}
}

// Mount registers the htmx endpoints of the board: the list, the sidebar, the create dialog and the actions of
// a backlog card, and the save of the edit page.
func (h *BoardHandlers) Mount(r chi.Router) {
	r.Get(state.DashboardPath, h.dashboard)
	r.Get("/board/list", h.list)
	r.Get("/board/frame", h.frame)
	r.Get("/board/sidebar", h.sidebar)
	r.Get("/board/tasks/branches", h.branches)
	r.Get("/board/tasks/create-workspaces", h.createWorkspaces)
	r.Get("/board/tasks/run-on-notice", h.runOnNotice)
	r.Get("/board/tasks/agent-options", h.agentOptions)
	r.Get("/board/tasks/agent-section", h.agentSection)
	r.Post(CreateTaskPath, h.createTask)
	r.Post("/board/tasks/{id}/start", h.startTask)
	r.Post("/board/tasks/{id}/delete", h.deleteTask)
	r.Post("/board/tasks/{id}/add-to-graph", h.addToGraph)
	r.Post("/board/tasks/{id}/detach", h.detachFromGraph)
	r.Post("/tasks/{id}/update", h.updateTask)
}

// title is the tab title of the board of the requested workspace; an unknown one keeps the plain name.
func (h *BoardHandlers) title(ctx context.Context, requested string) string {
	// A failed read is already logged by workspaceOptions; the tab then keeps the plain name.
	workspaces, err := h.workspaceOptions(ctx)
	if err != nil {
		return components.BoardTitle(ctx, "")
	}
	choice := state.ChooseWorkspace(requested, workspaces)
	if choice.Kind != state.ChoiceSelected {
		return components.BoardTitle(ctx, "")
	}
	return components.BoardTitle(ctx, choice.Name)
}

// color is the workspace color of the board of the requested workspace; empty when it has none or cannot be read.
func (h *BoardHandlers) color(ctx context.Context, requested string) string {
	workspaces, err := h.workspaceOptions(ctx)
	if err != nil {
		return ""
	}
	return state.BoardView{Choice: state.ChooseWorkspace(requested, workspaces), Workspaces: workspaces}.Color()
}

// boardTab renders the board of the requested workspace with the completed tasks hidden, as the Rust board does.
func (h *BoardHandlers) boardTab(ctx context.Context, requested string) templ.Component {
	view := h.view(ctx, requested, false, 1)
	view.Scope = newScope()
	return pages.BoardPage(view)
}

// newScope names a new board or edit instance. The scope is random, so two instances rendered by different requests
// (or by a server that was restarted) never share an element id in one document.
func newScope() string {
	return strings.ToLower(rand.Text()[:12])
}

// list serves the content of the list for the address in the query: the workspace, the completed toggle and the
// number of loaded pages. The listening element stays in the page and swaps only this content (see
// components.BoardList).
func (h *BoardHandlers) list(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, http.StatusOK, components.BoardListBody(h.listView(r)))
}

// frame serves the whole listening element for the same address as list. The controls that change the address (the
// workspace, the completed toggle, the load more) swap it, so the element keeps the address the user chose.
func (h *BoardHandlers) frame(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, http.StatusOK, components.BoardList(h.listView(r)))
}

// listView builds the view of the list for the address in the query.
func (h *BoardHandlers) listView(r *http.Request) state.BoardView {
	query := r.URL.Query()
	showCompleted := query.Get("completed") == "1"
	donePages := state.ClampPages(parseInt(query.Get("pages"), 1))
	view := h.view(r.Context(), query.Get("workspace"), showCompleted, donePages)
	view.Scope = state.SanitizeScope(query.Get("scope"))
	return view
}

// sidebar serves the content of the board part of the sidebar, which stays in the page and swaps only this content
// (see components.BoardSidebar). The query q narrows the workspaces to the matching ones; the attention list is never
// narrowed.
func (h *BoardHandlers) sidebar(w http.ResponseWriter, r *http.Request) {
	rows := state.FilterSidebar(h.sidebarRows(r.Context()), r.URL.Query().Get("q"))
	web.Render(w, r, http.StatusOK, components.SidebarBody(rows))
}

// createTab is the create tab, with the workspace of its address selected. A link in the address (kind and anchor)
// makes the new task a successor of the anchor task, as the graph asks for it; a kind that is not a link is ignored.
func (h *BoardHandlers) createTab(ctx context.Context, workspaceID string, kind string, anchor string, returnTo string) templ.Component {
	input := dto.TaskForm{WorkspaceID: workspaceID, Priority: state.DefaultPriority, ReturnTo: state.SafeReturnPath(returnTo)}
	if kind == string(state.NewTaskLinkNext) || kind == string(state.NewTaskLinkParallel) {
		input.LinkKind = kind
		input.LinkAnchor = anchor
	}
	form := createForm(newScope(), input)
	form.Nodes = h.nodeChoices(ctx, "")
	return pages.TaskCreatePage(form)
}

// createTask creates the task from the create tab, linked when the form says so. A form that does not validate, or a
// create that fails, keeps the page and what was typed, with the error shown in place of the result. A created task
// refreshes the list and, when nothing failed after the creation (its start, its dependencies), returns to the board.
func (h *BoardHandlers) createTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	form, err := dto.ParseTaskForm(w, r)
	if err != nil {
		web.Render(w, r, http.StatusOK, components.TaskEditResult(boundaryText(ctx, err)))
		return
	}
	newTask, link, err := form.ToNewTask()
	if err != nil {
		web.Render(w, r, http.StatusOK, components.TaskEditResult(boundaryText(ctx, err)))
		return
	}
	result, err := h.uc.CreateLinked.Execute(ctx, newTask, link)
	if err != nil {
		web.Render(w, r, http.StatusOK, components.TaskEditResult(boundaryText(ctx, err)))
		return
	}
	startError := ""
	if result.Created.StartError != nil {
		startError = result.Created.StartError.Error()
	}
	linkErrors := make([]string, 0, len(result.LinkErrors))
	for _, linkErr := range result.LinkErrors {
		linkErrors = append(linkErrors, linkErr.Error())
	}
	web.Trigger(w, boardRefreshEvent)
	web.Render(w, r, http.StatusOK, components.TaskCreated(state.ReturnPath(form.ReturnTo, form.WorkspaceID), startError, linkErrors))
}

// createForm is the state of the create page from what the address gives. It reads nothing: the workspaces, the
// branch list and the agent catalog (git and agent processes) are loaded by the page in the background
// (WorkspaceFieldsLazy, BranchSelectLazy, AgentSectionLazy), so they never delay it.
func createForm(scope string, input dto.TaskForm) state.CreateForm {
	agentState := state.AgentFormState{
		SelectedRuntime:  input.AgentRuntime,
		SelectedModel:    input.AgentModel,
		SelectedThinking: input.AgentThinking,
		SelectedProfile:  input.AgentProfile,
	}
	hasAgentOverrides := input.AgentRuntime != "" || input.AgentModel != "" || input.AgentThinking != "" || input.AgentProfile != ""
	return state.CreateForm{
		Node:         input.Node,
		Scope:        scope,
		WorkspaceID:  input.WorkspaceID,
		Title:        input.Title,
		Prompt:       input.Prompt,
		Priority:     priorityOrDefault(input.Priority),
		ViewMode:     input.ViewMode,
		BaseBranch:   input.BaseBranch,
		MemoryLimit:  input.MemoryLimit,
		CPULimit:     input.CPULimit,
		Agent:        agentState,
		ShowAdvanced: input.ShowAdvanced || hasAgentOverrides || input.Node != "",
		StartNow:     input.StartNow,
		LinkKind:     input.LinkKind,
		LinkAnchor:   input.LinkAnchor,
		ReturnTo:     state.SafeReturnPath(input.ReturnTo),
		BoardPath:    state.ReturnPath(input.ReturnTo, input.WorkspaceID),
	}
}

// agentOptions serves the dynamic agent options (model, thinking, profile) when the agent runtime changes.
func (h *BoardHandlers) agentOptions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	runtime := r.URL.Query().Get("agent_runtime")
	catalog, err := h.agentCatalog(ctx, parseRuntimeOrNil(runtime))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	agentState := state.AgentFormState{
		Catalog:         catalog,
		SelectedRuntime: runtime,
	}
	web.Render(w, r, http.StatusOK, components.AgentOptionsFields(scope, agentState))
}

// view builds what the list shows for the requested workspace. A failed read is reported in LoadError and
// leaves the other data empty, so the page still renders.
func (h *BoardHandlers) view(ctx context.Context, requested string, showCompleted bool, donePages int) state.BoardView {
	workspaces, err := h.workspaceOptions(ctx)
	if err != nil {
		return state.BoardView{Choice: state.WorkspaceChoice{Kind: state.ChoiceEmpty}, ShowCompleted: showCompleted, Pages: donePages, LoadError: err.Error()}
	}
	view := state.BoardView{
		Choice:        state.ChooseWorkspace(requested, workspaces),
		Workspaces:    workspaces,
		ShowCompleted: showCompleted,
		Pages:         donePages,
	}
	if view.Choice.Kind != state.ChoiceSelected {
		return view
	}
	tasks, err := h.loadTasks(ctx, view.Choice.ID, showCompleted, donePages)
	if err != nil {
		web.LogError(ctx, "could not load the tasks of the board", err)
		view.LoadError = err.Error()
	}
	view.Total = len(tasks.Tasks)
	view.HasMore = showCompleted && state.DoneHasMore(tasks.LastPageLen)
	view.Groups = state.GroupByStage(tasks.Tasks)

	return view
}

func (h *BoardHandlers) addToGraph(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	taskIDStr := chi.URLParam(r, "id")
	taskID, err := models.ParseTaskID(taskIDStr)
	if err != nil {
		http.Error(w, "invalid task id", http.StatusBadRequest)
		return
	}
	if h.uc.SetPosition != nil {
		_ = h.uc.SetPosition.Execute(ctx, taskID, 120, 120)
	}
	web.Trigger(w, boardRefreshEvent)
	w.WriteHeader(http.StatusOK)
}

func (h *BoardHandlers) detachFromGraph(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	taskIDStr := chi.URLParam(r, "id")
	taskID, err := models.ParseTaskID(taskIDStr)
	if err != nil {
		http.Error(w, "invalid task id", http.StatusBadRequest)
		return
	}
	if h.uc.DetachFromGraph != nil {
		if err := h.uc.DetachFromGraph.Execute(ctx, taskID); err != nil {
			slog.Error("failed to detach task from graph", "id", taskID, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	web.Trigger(w, boardRefreshEvent)
	w.WriteHeader(http.StatusOK)
}

// boardTasks is what loadTasks returns: the tasks of the board and the length of the last completed page
// (-1 when no completed page was requested).
type boardTasks struct {
	Tasks       []dto.TaskDTO
	LastPageLen int
}

// loadTasks reads the active tasks and, when the toggle is on, the requested pages of completed ones.
func (h *BoardHandlers) loadTasks(ctx context.Context, workspaceID string, showCompleted bool, donePages int) (boardTasks, error) {
	now := h.now()
	active, err := h.uc.List.Execute(ctx, &workspaceID)
	if err != nil {
		return boardTasks{}, fmt.Errorf("list active tasks: %w", err)
	}
	done := state.DonePages{LastPageLen: -1}
	if showCompleted {
		done, err = state.CollectDonePages(ctx, donePages, func(ctx context.Context, page int) ([]dto.TaskDTO, error) {
			rows, pageErr := h.uc.ListDone.Execute(ctx, &workspaceID, state.DonePageSize, state.DoneOffset(page))
			return tasksToDTO(rows, now), pageErr //nolint:wrapcheck // the domain error is user-visible and must stay identical
		})
		if err != nil {
			return boardTasks{}, fmt.Errorf("list completed tasks: %w", err)
		}
	}
	combined := state.CombineTasks(tasksToDTO(active, now), done.Tasks)
	return boardTasks{Tasks: state.FilterWorkspace(combined, workspaceID), LastPageLen: done.LastPageLen}, nil
}

// workspaceOptions lists the workspaces the board can show, as the switcher needs them. A failed read is
// logged and returned, so the page shows the error instead of a board with no workspaces.
func (h *BoardHandlers) workspaceOptions(ctx context.Context) ([]dto.WorkspaceOptionDTO, error) {
	refs, err := h.uc.Workspaces.List(ctx)
	if err != nil {
		web.LogError(ctx, "could not list the workspaces of the board", err)
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	options := make([]dto.WorkspaceOptionDTO, 0, len(refs))
	for _, ref := range refs {
		options = append(options, dto.WorkspaceOptionDTO{ID: ref.ID, Name: ref.Name, Path: ref.Path, BaseBranch: ref.BaseBranch, Color: ref.Color})
	}
	return options, nil
}

// tasksToDTO maps the domain tasks to the board view as of now.
func tasksToDTO(tasks []models.Task, now time.Time) []dto.TaskDTO {
	mapped := make([]dto.TaskDTO, 0, len(tasks))
	for _, task := range tasks {
		mapped = append(mapped, dto.TaskFromDomain(task, now))
	}
	return mapped
}

// priorityOrDefault keeps the priority the form sent, or the default one when it sent none.
func priorityOrDefault(priority string) string {
	if priority == "" {
		return state.DefaultPriority
	}
	return priority
}

// parseInt reads a number from the query, or returns fallback when it is not one.
func parseInt(raw string, fallback int) int {
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

// Sidebar builds the board part of the sidebar: the workspaces and the tasks that need the user. A failed
// read is shown in the sidebar, and the rows that could be read are still listed.
func (h *BoardHandlers) Sidebar(ctx context.Context) templ.Component {
	return components.BoardSidebar(h.sidebarRows(ctx))
}

// sidebarRows reads the rows of the board part of the sidebar.
func (h *BoardHandlers) sidebarRows(ctx context.Context) state.SidebarRows {
	workspaces, workspaceErr := h.workspaceOptions(ctx)
	active, taskErr := h.uc.List.Execute(ctx, nil)
	if taskErr != nil {
		web.LogError(ctx, "could not load the tasks of the sidebar", taskErr)
		active = nil
	}
	rows := state.BuildSidebar(workspaces, tasksToDTO(active, h.now()))
	rows.LoadError = firstErrorText(workspaceErr, taskErr)
	if h.uc.SidebarArranger == nil {
		return rows
	}
	ids := make([]string, 0, len(rows.Workspaces))
	for _, workspace := range rows.Workspaces {
		ids = append(ids, workspace.ID)
	}
	layout, layoutErr := h.uc.SidebarArranger.Arrange(ctx, ids)
	if layoutErr != nil {
		// The flat list is still a complete sidebar, so a failed layout read only loses the groups.
		web.LogError(ctx, "could not arrange the workspaces of the sidebar", layoutErr)
		return rows
	}
	return state.ApplyLayout(rows, layout)
}

// firstErrorText is the message of the first error that is set, or empty when none is.
func firstErrorText(errs ...error) string {
	for _, err := range errs {
		if err != nil {
			return err.Error()
		}
	}
	return ""
}

// defaultBranchOf is the base branch of the workspace, or empty when the workspace is not listed.
func defaultBranchOf(workspaces []dto.WorkspaceOptionDTO, workspaceID string) string {
	for _, workspace := range workspaces {
		if workspace.ID == workspaceID {
			return workspace.BaseBranch
		}
	}
	return ""
}

// branchesOf lists the branches a task of the workspace can start from. No workspace chosen means no branches.
func (h *BoardHandlers) branchesOf(ctx context.Context, workspaceID string) ([]dto.BranchOptionDTO, error) {
	if workspaceID == "" {
		return nil, nil
	}
	branches, err := h.uc.ListBranches.Execute(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}
	options := make([]dto.BranchOptionDTO, 0, len(branches))
	for _, branch := range branches {
		options = append(options, dto.BranchOptionFromDomain(branch))
	}
	return options, nil
}

// dashboardTab renders the global dashboard, the home of the app, as a new instance.
func (h *BoardHandlers) dashboardTab(ctx context.Context) templ.Component {
	view := h.dashboardView(ctx)
	view.Scope = newScope()
	return pages.DashboardPage(view)
}

// dashboard serves the content of the dashboard, which the listening element swaps in place.
func (h *BoardHandlers) dashboard(w http.ResponseWriter, r *http.Request) {
	view := h.dashboardView(r.Context())
	view.Scope = state.SanitizeScope(r.URL.Query().Get("scope"))
	web.Render(w, r, http.StatusOK, components.DashboardBody(view))
}

// dashboardView builds the dashboard: the running and pending tasks of every project and the global graph.
func (h *BoardHandlers) dashboardView(ctx context.Context) state.DashboardView {
	workspaces, err := h.workspaceOptions(ctx)
	if err != nil {
		return state.DashboardView{LoadError: err.Error()}
	}
	active, err := h.uc.List.Execute(ctx, nil)
	if err != nil {
		web.LogError(ctx, "could not load the tasks of the dashboard", err)
		view := state.BuildDashboard(workspaces, nil)
		view.LoadError = err.Error()
		return view
	}
	tasks := tasksToDTO(active, h.now())
	view := state.BuildDashboard(workspaces, tasks)

	var graphDTO dto.TaskGraphDTO
	if h.uc.GetGraph != nil {
		graph, graphErr := h.uc.GetGraph.Execute(ctx, "")
		if graphErr == nil {
			graphDTO = dto.TaskGraphFromDomain(graph)
		} else {
			slog.Warn("could not load the global graph", "error", graphErr)
		}
	}
	view.Graph = state.BuildGraph("", tasks, graphDTO, false, nil)
	view.Loose = state.LooseTasks("", tasks, graphDTO, false, nil)
	nodeIDs := make([]string, len(view.Graph.Nodes))
	for i, node := range view.Graph.Nodes {
		nodeIDs[i] = node.Task.ID
	}
	edges := make([][2]string, len(view.Graph.Edges))
	for i, edge := range view.Graph.Edges {
		edges[i] = [2]string{edge.PredecessorID, edge.SuccessorID}
	}
	view.Positions = state.ResolvePositions(nodeIDs, edges, state.SavedPositions(graphDTO))
	view.Viewport = state.DefaultViewport()

	for i := range view.AttentionTasks {
		_, inGraph := view.Positions[view.AttentionTasks[i].Task.ID]
		view.AttentionTasks[i].InGraph = inGraph
		view.AttentionTasks[i].Agent = h.executingAgent(view.AttentionTasks[i].Task)
	}
	for i := range view.RunningTasks {
		_, inGraph := view.Positions[view.RunningTasks[i].Task.ID]
		view.RunningTasks[i].InGraph = inGraph
		view.RunningTasks[i].Agent = h.executingAgent(view.RunningTasks[i].Task)
	}
	for i := range view.PendingTasks {
		_, inGraph := view.Positions[view.PendingTasks[i].Task.ID]
		view.PendingTasks[i].InGraph = inGraph
	}

	return view
}

// executingAgent is the runtime that runs the task, or else the one stored in it; empty when neither is known.
func (h *BoardHandlers) executingAgent(task dto.TaskDTO) string {
	if h.uc.RunningRuntimes != nil {
		if id, err := models.ParseTaskID(task.ID); err == nil {
			if runtime, ok := h.uc.RunningRuntimes.RunningRuntime(id); ok {
				return runtime.String()
			}
		}
	}
	if task.AgentRuntime != nil {
		return *task.AgentRuntime
	}
	return ""
}
