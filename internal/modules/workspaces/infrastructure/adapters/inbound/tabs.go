//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"

	"github.com/a-h/templ"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/workspaces/domain/models"
	"iworkflow/internal/modules/workspaces/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/workspaces/presentation/components"
	"iworkflow/internal/modules/workspaces/presentation/pages"
	"iworkflow/internal/modules/workspaces/presentation/state"
)

// ListTab renders the workspaces tab: the list and the button that opens the registration tab.
func (h *Handlers) ListTab(ctx context.Context, _ dock.Params) templ.Component {
	return pages.WorkspacesPage(state.WorkspacesPage{
		NewHref:    state.NewPath,
		GroupsHref: state.GroupsPath,
		Table:      h.table(ctx, nil),
	})
}

// NewTab renders the registration tab: the form and the folder picker.
func (h *Handlers) NewTab(ctx context.Context, _ dock.Params) templ.Component {
	return pages.WorkspaceNewPage(state.NewPage{
		Form:     h.registerForm(ctx, dto.RegisterWorkspaceDTO{}),
		ListHref: state.ListPath,
	})
}

// EditTab renders the edit tab of one workspace. A missing or unknown workspace shows its message.
func (h *Handlers) EditTab(ctx context.Context, params dock.Params) templ.Component {
	id, err := models.ParseWorkspaceID(params["id"])
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	workspace, err := h.uc.Get.Execute(ctx, id)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	page := state.EditPage{
		ID:         workspace.ID.String(),
		Name:       workspace.Name,
		Path:       workspace.Path,
		BaseBranch: workspace.BaseBranch,
	}
	if workspace.Color != nil {
		page.Color = *workspace.Color
	}
	// Lock check, runtime probes and the AGENTS.md listing are independent reads, so they overlap. Each step
	// fills its own variables; the page is assembled after they all finish.
	var (
		locked     bool
		lockReason string
		runtimes   []state.AgentsOption
		options    []models.AgentsFileOption
		listErr    error
	)
	if err := runConcurrently(
		func() { locked, lockReason = h.pathLock(ctx, id) },
		func() { runtimes = h.runtimeOptions(ctx) },
		func() { options, listErr = h.uc.ListAgentsFiles.Execute(ctx) },
	); err != nil {
		return shared.ErrorText(err.Error())
	}
	page.PathLocked, page.PathLockReason = locked, lockReason
	page.Runtimes = runtimes
	page.DefaultRuntime = savedRuntime(workspace.DefaultRuntime, page.Runtimes)
	if listErr != nil {
		page.OptionsError = components.AgentsLoadFailedText(ctx, listErr)
	}
	page.Options = agentsOptions(options)
	return pages.WorkspaceEditPage(page)
}

// savedRuntime is the default agent the edit form selects: the saved one while it still exists, and
// otherwise empty, the system agent every launch falls back to.
func savedRuntime(saved *string, runtimes []state.AgentsOption) string {
	if saved == nil {
		return ""
	}
	for _, option := range runtimes {
		if option.Value == *saved {
			return *saved
		}
	}
	return ""
}
