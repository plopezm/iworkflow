package application

import (
	"context"
	"fmt"
	"sort"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// WorkspaceAccessDeps are the collaborators of WorkspaceAccess. Catalog may be nil: then no workspace is registered for the
// bots and none can be assigned.
type WorkspaceAccessDeps struct {
	Access  outbound.WorkspaceAccessRepository
	Catalog outbound.WorkspaceCatalog
	Policy  models.WorkspacePolicy
}

// WorkspaceAccess manages which registered workspaces each bot may see, and resolves them when they are used. It stores ids
// only: a path is read from the catalog every time it is needed.
type WorkspaceAccess struct{ deps WorkspaceAccessDeps }

// NewWorkspaceAccess builds the use case.
func NewWorkspaceAccess(deps WorkspaceAccessDeps) *WorkspaceAccess {
	return &WorkspaceAccess{deps: deps}
}

// WorkspaceChoice is a registered workspace as the bot editor offers it. Refused says it cannot be given to a bot (it is or
// contains the data folder or the home folder, or lies inside the data folder).
type WorkspaceChoice struct {
	ID      string
	Name    string
	Path    string
	Refused bool
}

// Granted returns the workspaces the bot may see now, in id order. An assignment whose workspace is gone, or whose path is
// now refused, grants nothing and is left out.
func (u *WorkspaceAccess) Granted(ctx context.Context, botID string) ([]models.GrantedWorkspace, error) {
	assigned, err := u.deps.Access.ListWorkspaceAccess(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("read the workspaces of the bot: %w", err)
	}
	if len(assigned) == 0 {
		return nil, nil
	}
	refs, err := u.refs(ctx)
	if err != nil {
		return nil, err
	}
	byID := indexRefs(refs)
	sort.Slice(assigned, func(i, j int) bool { return assigned[i].WorkspaceID() < assigned[j].WorkspaceID() })
	var granted []models.GrantedWorkspace
	for _, a := range assigned {
		ref, ok := byID[a.WorkspaceID()]
		if !ok || models.CheckWorkspacePath(ref.Path, u.deps.Policy) != nil {
			continue
		}
		granted = append(granted, models.GrantedWorkspace{WorkspaceID: ref.ID, Name: ref.Name, Path: ref.Path, Write: a.Write()})
	}
	return granted, nil
}

// Assigned returns the assignments of the bot, in id order.
func (u *WorkspaceAccess) Assigned(ctx context.Context, botID string) ([]models.WorkspaceAccess, error) {
	assigned, err := u.deps.Access.ListWorkspaceAccess(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("read the workspaces of the bot: %w", err)
	}
	sort.Slice(assigned, func(i, j int) bool { return assigned[i].WorkspaceID() < assigned[j].WorkspaceID() })
	return assigned, nil
}

// Check reports whether every assignment names a registered workspace that may be given to a bot. It fails with
// ErrWorkspaceNotFound or ErrWorkspaceRefused, and stores nothing.
func (u *WorkspaceAccess) Check(ctx context.Context, access []models.WorkspaceAccess) error {
	if len(access) == 0 {
		return nil
	}
	refs, err := u.refs(ctx)
	if err != nil {
		return err
	}
	byID := indexRefs(refs)
	for _, a := range access {
		ref, ok := byID[a.WorkspaceID()]
		if !ok {
			return fmt.Errorf("%w: %s", berrors.ErrWorkspaceNotFound, a.WorkspaceID())
		}
		if err := models.CheckWorkspacePath(ref.Path, u.deps.Policy); err != nil {
			return fmt.Errorf("workspace %s: %w", ref.Name, err)
		}
	}
	return nil
}

// Replace checks the assignments and, when they all pass, replaces the bot's assignments with them. A workspace listed twice
// is kept once, writable when either entry is.
func (u *WorkspaceAccess) Replace(ctx context.Context, botID string, access []models.WorkspaceAccess) error {
	if err := u.Check(ctx, access); err != nil {
		return err
	}
	merged := map[string]bool{}
	for _, a := range access {
		merged[a.WorkspaceID()] = merged[a.WorkspaceID()] || a.Write()
	}
	unique := make([]models.WorkspaceAccess, 0, len(merged))
	for id, write := range merged {
		a, err := models.NewWorkspaceAccess(id, write)
		if err != nil {
			return fmt.Errorf("build the access of workspace %s: %w", id, err)
		}
		unique = append(unique, a)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i].WorkspaceID() < unique[j].WorkspaceID() })
	if err := u.deps.Access.ReplaceWorkspaceAccess(ctx, botID, unique); err != nil {
		return fmt.Errorf("save the workspaces of the bot: %w", err)
	}
	return nil
}

// Choices lists every registered workspace, in catalog order, flagging the ones that cannot be given to a bot.
func (u *WorkspaceAccess) Choices(ctx context.Context) ([]WorkspaceChoice, error) {
	refs, err := u.refs(ctx)
	if err != nil {
		return nil, err
	}
	choices := make([]WorkspaceChoice, 0, len(refs))
	for _, ref := range refs {
		choices = append(choices, WorkspaceChoice{
			ID: ref.ID, Name: ref.Name, Path: ref.Path,
			Refused: models.CheckWorkspacePath(ref.Path, u.deps.Policy) != nil,
		})
	}
	return choices, nil
}

// refs reads the catalog; without one there are no workspaces.
func (u *WorkspaceAccess) refs(ctx context.Context) ([]outbound.WorkspaceRef, error) {
	if u.deps.Catalog == nil {
		return nil, nil
	}
	refs, err := u.deps.Catalog.ListWorkspaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the workspaces: %w", err)
	}
	return refs, nil
}

// indexRefs maps each workspace id to its reference.
func indexRefs(refs []outbound.WorkspaceRef) map[string]outbound.WorkspaceRef {
	byID := make(map[string]outbound.WorkspaceRef, len(refs))
	for _, ref := range refs {
		byID[ref.ID] = ref
	}
	return byID
}
