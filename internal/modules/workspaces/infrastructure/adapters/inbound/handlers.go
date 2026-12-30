//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"golang.org/x/sync/errgroup"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/workspaces/domain/models"
	"iworkflow/internal/modules/workspaces/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/workspaces/presentation/components"
	"iworkflow/internal/modules/workspaces/presentation/pages"
	"iworkflow/internal/modules/workspaces/presentation/state"
)

// fragmentStatus is the status of every htmx response, including the domain errors. htmx 2 does not
// swap 4xx or 5xx responses by default, so an error would never reach the user; the message is the
// fragment itself. Changing it needs a responseHandling rule in web/static/js/ui.js first.
const fragmentStatus = http.StatusOK

// Handlers serves the workspaces tabs and their htmx requests.
type Handlers struct {
	uc UseCases
}

// NewHandlers builds the handlers over the use cases.
func NewHandlers(uc UseCases) *Handlers {
	return &Handlers{uc: uc}
}

// Mount registers the htmx endpoints. The tab pages are served by the dock, see ListTab and EditTab.
func (h *Handlers) Mount(r chi.Router) {
	r.Post("/workspaces/register", h.register)
	r.Get("/workspaces/register/dismiss", h.dismissPrompt)
	r.Get("/workspaces/register/groups", h.registerGroups)
	r.Get("/workspaces/register/runtimes", h.registerRuntimes)
	r.Get(state.BranchesPath, h.branches)
	r.Get("/workspaces/{id}/edit/groups", h.editGroups)
	r.Post("/workspaces/{id}/update", h.update)
	r.Post("/workspaces/{id}/delete", h.delete)
	r.Get("/workspaces/table", h.tableBody)
	r.Get("/workspaces/directories", h.openPicker)
	r.Get("/workspaces/directories/entries", h.pickerEntries)
	r.Get("/workspaces/directories/select", h.selectDirectory)
	r.Post("/workspaces/directories/create", h.createDirectory)
}

// register registers the folder. It answers with the registration slot (form, notices, confirmation)
// and, on success, with the refreshed table as an out-of-band swap.
func (h *Handlers) register(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		writeFragments(w, r, components.WorkspaceRegister(state.RegisterForm{Error: err.Error()}))
		return
	}
	input := dto.RegisterWorkspaceFromForm(r.PostForm)
	workspace, err := h.uc.Register.Execute(ctx, input.ToNewWorkspace())
	outcome, err := dto.FromRegisterOutcome(workspace, err)

	if err == nil && outcome.NeedsInitialization == nil {
		err = h.assignGroup(ctx, workspace.ID.String(), input.GroupID)
	}
	switch {
	case err != nil:
		form := h.registerForm(ctx, input)
		form.Error = err.Error()
		writeFragments(w, r, components.WorkspaceRegister(form))
	case outcome.NeedsInitialization != nil:
		form := h.registerForm(ctx, input)
		form.Prompt = &state.InitializationPrompt{
			Path:           outcome.NeedsInitialization.Path,
			Reason:         string(outcome.NeedsInitialization.Reason),
			Name:           input.Name,
			BaseBranch:     deref(input.BaseBranch),
			AgentsFileID:   deref(input.AgentsFileID),
			DefaultRuntime: deref(input.DefaultRuntime),
			Color:          deref(input.Color),
			GroupID:        input.GroupID,
		}
		writeFragments(w, r, components.WorkspaceRegister(form))
	default:
		writeFragments(w, r, pages.RegisterSaved(state.ListPath))
	}
}

// assignGroup puts the registered workspace in the chosen group. The workspace is already registered when it fails, so
// the message says so: submitting again would only fail with a duplicated path.
func (h *Handlers) assignGroup(ctx context.Context, workspaceID string, groupID string) error {
	if groupID == "" || h.uc.Groups == nil {
		return nil
	}
	if err := h.uc.Groups.Assign(ctx, workspaceID, groupID); err != nil {
		return fmt.Errorf("%s: %w", components.GroupAssignFailedText(ctx), err)
	}
	return nil
}

// dismissPrompt removes the initialization prompt without sending anything.
func (h *Handlers) dismissPrompt(w http.ResponseWriter, r *http.Request) {
	writeFragments(w, r, components.EmptyRegisterPrompt())
}

// update edits a workspace. Success replaces the edit tab with the list. A rejection keeps the tab open with the exact
// reason (and the confirmation checkbox of an unconfirmed move). A failed worktree repair is a notice: the path is saved,
// so the tab stays open to show it.
func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeFragments(w, r, shared.ErrorText(err.Error()))
		return
	}
	id, err := models.ParseWorkspaceID(chi.URLParam(r, "id"))
	if err == nil {
		input := dto.UpdateWorkspaceFromForm(r.PostForm)
		_, err = h.uc.Update.Execute(r.Context(), id, input.ToWorkspaceUpdate())
	}
	if err != nil {
		writeFragments(w, r, pages.EditRejection(editFailure(err)))
		return
	}
	writeFragments(w, r, pages.EditSaved(state.ListPath))
}

// delete removes a workspace and answers with the new table, with the error of the attempt if it failed.
func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseWorkspaceID(chi.URLParam(r, "id"))
	if err == nil {
		err = h.uc.Delete.Execute(ctx, id)
	}
	writeFragments(w, r, components.WorkspaceTable(h.table(ctx, err)))
}

// openPicker opens the folder picker at the requested path (the home folder when it is empty).
// tableBody answers the periodic refresh of the table: only its content, which the page morphs in place.
func (h *Handlers) tableBody(w http.ResponseWriter, r *http.Request) {
	writeFragments(w, r, components.WorkspaceTableBody(h.table(r.Context(), nil)))
}

func (h *Handlers) openPicker(w http.ResponseWriter, r *http.Request) {
	picker := h.picker(r.Context(), strings.TrimSpace(r.URL.Query().Get("path")))
	writeFragments(w, r, components.DirectoryPicker(picker))
}

// pickerEntries answers with the sub-folders of a path, filtered by name. It replaces only the list,
// so the filter input keeps its focus while the user types.
func (h *Handlers) pickerEntries(w http.ResponseWriter, r *http.Request) {
	picker := h.picker(r.Context(), strings.TrimSpace(r.URL.Query().Get("path")))
	picker.Entries = state.FilterEntries(picker.Entries, r.URL.Query().Get("filter"))
	writeFragments(w, r, components.PickerEntries(picker))
}

// selectDirectory closes the picker and sets the chosen path in the registration form.
func (h *Handlers) selectDirectory(w http.ResponseWriter, r *http.Request) {
	chosen := strings.TrimSpace(r.URL.Query().Get("path"))
	writeFragments(w, r, components.DirectoryPicker(state.DirectoryPicker{}), components.PathInput(chosen, true))
}

// createDirectory creates a folder inside the open one and navigates to it. On failure the picker
// stays on the parent and shows the message.
func (h *Handlers) createDirectory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		writeFragments(w, r, components.DirectoryPicker(state.DirectoryPicker{Open: true, Error: err.Error()}))
		return
	}
	parent := strings.TrimSpace(r.PostForm.Get("parent"))
	created, err := h.uc.CreateDirectory.Execute(ctx, parent, r.PostForm.Get("name"))
	if err != nil {
		picker := h.picker(ctx, parent)
		picker.Error = err.Error()
		writeFragments(w, r, components.DirectoryPicker(picker))
		return
	}
	writeFragments(w, r, components.DirectoryPicker(h.picker(ctx, created)))
}

// picker lists path for the picker. A failure is shown in the picker instead of being returned.
func (h *Handlers) picker(ctx context.Context, path string) state.DirectoryPicker {
	listing, err := h.uc.BrowseDirectory.Execute(ctx, path)
	if err != nil {
		return state.DirectoryPicker{Open: true, Path: path, Error: err.Error()}
	}
	view := dto.FromDirectoryListing(listing)
	entries := make([]state.DirectoryEntry, 0, len(view.Entries))
	for _, entry := range view.Entries {
		entries = append(entries, state.DirectoryEntry{Name: entry.Name, Path: entry.Path, IsGitRepo: entry.IsGitRepo})
	}
	return state.DirectoryPicker{Open: true, Path: view.Path, Parent: deref(view.Parent), Entries: entries}
}

// table lists the workspaces. deleteErr is the error of the attempt that produced this table, if any.
func (h *Handlers) table(ctx context.Context, deleteErr error) state.TableView {
	view := state.TableView{}
	if deleteErr != nil {
		view.Error = deleteErr.Error()
	}
	entries, err := h.uc.ListWithMemory.Execute(ctx)
	if err != nil {
		view.Error = err.Error()
		return view
	}
	groups, groupOf, order := h.groupDirectory(ctx)
	rowsByGroup := map[string][]state.WorkspaceRow{}
	for _, entry := range entries {
		row := workspaceRow(dto.FromWorkspace(entry.Workspace), memoryChip(entry.Memory))
		groupID := ""
		if group, ok := groups[groupOf[row.ID]]; ok {
			row.GroupName, row.GroupColor = group.Name, group.Color
			groupID = group.ID
		}
		rowsByGroup[groupID] = append(rowsByGroup[groupID], row)
	}
	// Workspaces come grouped, in the order of the groups, with the ungrouped ones last.
	ordered := append(append([]string{}, order...), "")
	grouped := len(entries) > len(rowsByGroup[""])
	for _, id := range ordered {
		for i, row := range rowsByGroup[id] {
			row.SectionStart = grouped && i == 0
			view.Rows = append(view.Rows, row)
		}
	}
	return view
}

// groupDirectory reads the groups by id and the group id of each workspace. Without a directory, or when it cannot be
// read, nothing is grouped: the screens still work, they just show no groups.
func (h *Handlers) groupDirectory(ctx context.Context) (map[string]GroupInfo, map[string]string, []string) {
	if h.uc.Groups == nil {
		return nil, nil, nil
	}
	list, groupOf, err := h.uc.Groups.Directory(ctx)
	if err != nil {
		return nil, nil, nil
	}
	byID := make(map[string]GroupInfo, len(list))
	order := make([]string, 0, len(list))
	for _, group := range list {
		byID[group.ID] = group
		order = append(order, group.ID)
	}
	return byID, groupOf, order
}

// registerForm builds the registration form, echoing the submitted values and offering the stored
// AGENTS.md files. A failure to list them leaves the options empty, as the Rust version did.
func (h *Handlers) registerForm(ctx context.Context, input dto.RegisterWorkspaceDTO) state.RegisterForm {
	var (
		options  []state.AgentsOption
		runtimes []state.AgentsOption
	)
	// The two lookups are independent reads (a database query and the runtime probes), so they overlap.
	// A failed lookup leaves its options empty, as a failure to list them always did.
	// Runtimes that would have to be probed now are asked for by the form once it is shown.
	pending := !h.uc.ListAgentRuntimes.Ready(ctx)
	_ = runConcurrently( //nolint:errcheck // degrades to empty options; see above
		func() { options = h.agentsOptions(ctx) },
		func() {
			if !pending {
				runtimes = h.runtimeOptions(ctx)
			}
		},
	)
	return state.RegisterForm{
		Name:            input.Name,
		Path:            input.Path,
		BaseBranch:      deref(input.BaseBranch),
		AgentsFileID:    deref(input.AgentsFileID),
		Options:         options,
		DefaultRuntime:  deref(input.DefaultRuntime),
		Color:           deref(input.Color),
		Runtimes:        runtimes,
		RuntimesPending: pending,
		GroupID:         input.GroupID,
	}
}

// errStepPanicked reports that one of the concurrent steps panicked.
var errStepPanicked = errors.New("a concurrent step panicked")

// runConcurrently runs every step in its own goroutine and returns when all of them have finished. Each step
// must write only to variables no other step touches, and the caller reads them after this returns. A panic in a
// step is contained here, as net/http contained it when the steps ran on the request goroutine: it comes back as
// an error wrapping errStepPanicked instead of ending the process.
func runConcurrently(steps ...func()) error {
	var group errgroup.Group
	for _, step := range steps {
		group.Go(func() (err error) {
			defer func() {
				if recovered := recover(); recovered != nil {
					err = fmt.Errorf("%w: %v", errStepPanicked, recovered)
				}
			}()
			step()
			return nil
		})
	}
	return group.Wait() //nolint:wrapcheck // the error is already wrapped by the recovering step
}

// registerRuntimes answers the default agent selector of a form shown before the agents were known.
func (h *Handlers) registerRuntimes(w http.ResponseWriter, r *http.Request) {
	writeFragments(w, r, components.RegisterRuntimes(h.runtimeOptions(r.Context()), r.URL.Query().Get("default_runtime")))
}

// registerGroups answers the group selector of the registration form. The form asks for it once it is shown, so reading
// the groups never delays the page.
func (h *Handlers) registerGroups(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	writeFragments(w, r, components.RegisterGroups(state.RegisterGroups{
		Options:  h.groupOptions(ctx),
		Selected: r.URL.Query().Get("group_id"),
	}))
}

// editGroups answers the group selector of the edit tab. The tab asks for it once it is shown, so reading the groups
// never delays the page.
func (h *Handlers) editGroups(w http.ResponseWriter, r *http.Request) {
	writeFragments(w, r, pages.EditGroups(h.editGroupsState(r.Context(), chi.URLParam(r, "id"))))
}

// editGroupsState lists the groups for the edit tab, with the workspace's current group selected. A directory error
// intentionally degrades to an empty slot: the selector is optional, so the tab stays usable without it.
func (h *Handlers) editGroupsState(ctx context.Context, id string) state.EditGroups {
	groups := state.EditGroups{ID: id}
	if h.uc.Groups == nil {
		return groups
	}
	list, groupOf, err := h.uc.Groups.Directory(ctx)
	if err != nil {
		return groups
	}
	for _, group := range list {
		groups.Options = append(groups.Options, state.GroupOption{ID: group.ID, Name: group.Name})
	}
	groups.Selected = groupOf[id]
	return groups
}

// groupOptions lists the groups the new workspace can be put in. Without groups the selector is not shown.
func (h *Handlers) groupOptions(ctx context.Context) []state.GroupOption {
	if h.uc.Groups == nil {
		return nil
	}
	list, _, err := h.uc.Groups.Directory(ctx)
	if err != nil || len(list) == 0 {
		return nil
	}
	options := make([]state.GroupOption, 0, len(list))
	for _, group := range list {
		options = append(options, state.GroupOption{ID: group.ID, Name: group.Name})
	}
	return options
}

// runtimeOptions lists the agents that can be chosen as the default of a workspace.
func (h *Handlers) runtimeOptions(ctx context.Context) []state.AgentsOption {
	ids := h.uc.ListAgentRuntimes.Execute(ctx)
	options := make([]state.AgentsOption, 0, len(ids))
	for _, id := range ids {
		options = append(options, state.AgentsOption{Value: id, Label: id})
	}
	return options
}

func (h *Handlers) agentsOptions(ctx context.Context) []state.AgentsOption {
	options, err := h.uc.ListAgentsFiles.Execute(ctx)
	if err != nil {
		return nil
	}
	return agentsOptions(options)
}

// agentsOptions maps the stored AGENTS.md files to the drop-down options.
func agentsOptions(options []models.AgentsFileOption) []state.AgentsOption {
	converted := make([]state.AgentsOption, 0, len(options))
	for _, option := range options {
		view := dto.FromAgentsFileOption(option)
		converted = append(converted, state.AgentsOption{Value: view.ID, Label: view.Description})
	}
	return converted
}

func workspaceRow(workspace dto.WorkspaceDTO, memory state.MemoryChip) state.WorkspaceRow {
	return state.WorkspaceRow{
		ID:           workspace.ID,
		Name:         workspace.Name,
		Path:         workspace.Path,
		BaseBranch:   workspace.BaseBranch,
		Color:        workspace.Color,
		BoardHref:    "/board/" + workspace.ID,
		EditHref:     "/workspaces/" + workspace.ID + "/edit",
		FilesHref:    "/workspaces/" + workspace.ID,
		MemoriesHref: "/workspaces/" + workspace.ID + "/memories",
		TerminalHref: "/workspaces/" + workspace.ID + "/terminal",
		BranchesHref: "/workspaces/" + workspace.ID + "/branches",
		Memory:       memory,
	}
}

// memoryChip maps the memory summary of a workspace to the view-model of its Engram chip. A disabled provider
// gives a hidden chip, so the row shows no chip at all.
func memoryChip(summary models.MemorySummary) state.MemoryChip {
	chip := state.MemoryChip{Count: summary.Count, State: state.MemoryChipUnavailable}
	switch summary.State {
	case models.MemoryAvailable:
		chip.State = state.MemoryChipAvailable
	case models.MemoryEmpty:
		chip.State = state.MemoryChipEmpty
	case models.MemoryDisabled:
		chip.State = state.MemoryChipHidden
	default:
		chip.State = state.MemoryChipUnavailable
	}
	return chip
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// writeFragments renders the components one after another as a single htmx response.
func writeFragments(w http.ResponseWriter, r *http.Request, fragments ...templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(fragmentStatus)
	for _, fragment := range fragments {
		if err := fragment.Render(r.Context(), w); err != nil {
			return
		}
	}
}

// branches answers the content of the base branch field for the repository at the "path" of the form. The first request
// lists what the repository already knows and returns at once; its answer asks for the same list after fetching the
// remotes, so a branch pushed from elsewhere (origin/develop) shows up without having delayed the field. A path that is
// not a repository (yet) leaves a text field, which still lets a new repository start on the branch typed there.
func (h *Handlers) branches(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	refresh := query.Get("refresh") == "1"
	field := state.BaseBranchField{
		Edit:     query.Get("slot") == state.BranchesEditSlot,
		Selected: strings.TrimSpace(query.Get("base_branch")),
	}
	if path := strings.TrimSpace(query.Get("path")); path != "" {
		choices, err := h.uc.ListBranchChoices.Execute(ctx, path, refresh)
		if err == nil {
			field.Branches = choices.Branches
			field.Refreshing = !refresh && len(choices.Branches) > 0
			if choices.RefreshErr != nil {
				// Best effort: a remote that cannot be reached leaves the branches already known listable.
				web.LogError(ctx, "could not refresh the remote branches", choices.RefreshErr)
			}
		}
	}
	writeFragments(w, r, components.BaseBranchContent(field))
}
