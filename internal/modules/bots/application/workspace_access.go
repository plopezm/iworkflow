package application

import (
	"context"
	"fmt"
	"log/slog"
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

// WorkspaceAccess manages which registered workspaces each bot may see, and resolves them when they are used. It stores the id
// of each workspace and the real path it had when assigned. On every use the catalog gives the path the workspace resolves to
// now, and an assignment grants only while that is still the recorded path.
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

// Granted returns the workspaces the bot may see now, in id order. An assignment grants only while its workspace is registered,
// still resolves to the real path recorded when it was assigned, and that path may be given to a bot. Any other assignment
// grants nothing and is left out.
func (u *WorkspaceAccess) Granted(ctx context.Context, botID string) ([]models.GrantedWorkspace, error) {
	live, byID, err := u.live(ctx, botID)
	if err != nil {
		return nil, err
	}
	var granted []models.GrantedWorkspace
	for _, a := range live {
		ref := byID[a.WorkspaceID()]
		granted = append(granted, models.GrantedWorkspace{WorkspaceID: ref.ID, Name: ref.Name, Path: ref.Path, Write: a.Write()})
	}
	return granted, nil
}

// Assigned returns the assignments of the bot that still grant access, in id order. An assignment that no longer grants is left
// out, so the settings screen does not show it as active; the user has to assign the workspace again.
func (u *WorkspaceAccess) Assigned(ctx context.Context, botID string) ([]models.WorkspaceAccess, error) {
	live, _, err := u.live(ctx, botID)
	if err != nil {
		return nil, err
	}
	return live, nil
}

// live returns the assignments of the bot that grant access now, in id order, with the catalog reference each one resolves to.
func (u *WorkspaceAccess) live(ctx context.Context, botID string) ([]models.WorkspaceAccess, map[string]outbound.WorkspaceRef, error) {
	assigned, err := u.deps.Access.ListWorkspaceAccess(ctx, botID)
	if err != nil {
		return nil, nil, fmt.Errorf("read the workspaces of the bot: %w", err)
	}
	if len(assigned) == 0 {
		return nil, nil, nil
	}
	refs, err := u.refs(ctx)
	if err != nil {
		return nil, nil, err
	}
	byID := indexRefs(refs)
	sort.Slice(assigned, func(i, j int) bool { return assigned[i].WorkspaceID() < assigned[j].WorkspaceID() })
	live := make([]models.WorkspaceAccess, 0, len(assigned))
	for _, a := range assigned {
		ref, ok := byID[a.WorkspaceID()]
		if !ok || !u.stillGrants(a, ref) {
			// The bot keeps its assignment in the store but cannot use it: the log says why, so the user can assign it again.
			slog.Warn("bot workspace assignment dropped", "bot", botID, "workspace", a.WorkspaceID(), "reason", dropReason(ok, ref))
			continue
		}
		live = append(live, a)
	}
	return live, byID, nil
}

// dropReason says in words why an assignment no longer grants its workspace.
func dropReason(registered bool, ref outbound.WorkspaceRef) string {
	switch {
	case !registered:
		return "the workspace is no longer registered"
	case ref.Missing:
		return "the workspace folder is missing"
	}
	return "the workspace no longer resolves to the path it was assigned at, or may not be given to a bot"
}

// stillGrants reports whether an assignment grants its workspace now: the workspace resolves to the real path recorded when it
// was assigned, its folder exists, and that path may still be given to a bot. An assignment with no recorded path grants nothing.
func (u *WorkspaceAccess) stillGrants(a models.WorkspaceAccess, ref outbound.WorkspaceRef) bool {
	if ref.Missing || a.RealPath() == "" || ref.Path != a.RealPath() {
		return false
	}
	return models.CheckWorkspacePath(ref.Path, u.deps.Policy) == nil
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
	return u.checkAgainst(indexRefs(refs), access)
}

// checkAgainst is Check over the catalog already read.
func (u *WorkspaceAccess) checkAgainst(byID map[string]outbound.WorkspaceRef, access []models.WorkspaceAccess) error {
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
// is kept once, writable when either entry is. Each assignment is bound to the real path its workspace resolves to now, which
// is the path it grants on later uses.
func (u *WorkspaceAccess) Replace(ctx context.Context, botID string, access []models.WorkspaceAccess) error {
	var byID map[string]outbound.WorkspaceRef
	if len(access) > 0 {
		refs, err := u.refs(ctx)
		if err != nil {
			return err
		}
		byID = indexRefs(refs)
		if err := u.checkAgainst(byID, access); err != nil {
			return err
		}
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
		a, err = a.BoundTo(byID[id].Path)
		if err != nil {
			return fmt.Errorf("bind the access of workspace %s: %w", byID[id].Name, err)
		}
		unique = append(unique, a)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i].WorkspaceID() < unique[j].WorkspaceID() })
	if err := u.deps.Access.ReplaceWorkspaceAccess(ctx, botID, unique); err != nil {
		return fmt.Errorf("save the workspaces of the bot: %w", err)
	}
	return nil
}

// Choices lists every registered workspace, in catalog order, flagging the ones that cannot be given to a bot: the ones whose
// folder is missing, and the ones the policy refuses.
func (u *WorkspaceAccess) Choices(ctx context.Context) ([]WorkspaceChoice, error) {
	refs, err := u.refs(ctx)
	if err != nil {
		return nil, err
	}
	choices := make([]WorkspaceChoice, 0, len(refs))
	for _, ref := range refs {
		choices = append(choices, WorkspaceChoice{
			ID: ref.ID, Name: ref.Name, Path: ref.Path,
			Refused: ref.Missing || models.CheckWorkspacePath(ref.Path, u.deps.Policy) != nil,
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
