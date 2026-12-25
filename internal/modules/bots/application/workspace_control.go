package application

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// WorkspaceControlDeps are the collaborators of the workspaces tool. Catalog lists the registered workspaces, Registry resolves and
// registers folders, Gate asks for each registration, and Policy names the folders no workspace may be.
type WorkspaceControlDeps struct {
	Catalog  outbound.WorkspaceCatalog
	Registry outbound.WorkspaceRegistry
	Gate     *ToolGate
	Policy   models.WorkspacePolicy
}

// WorkspaceControl lists the registered workspaces, and registers a folder as one. Listing runs at once. Registering is a write:
// it goes through the gate, and only the repository root the user approved is registered.
type WorkspaceControl struct{ deps WorkspaceControlDeps }

// NewWorkspaceControl builds the use case. It fails when a collaborator is missing.
func NewWorkspaceControl(deps WorkspaceControlDeps) (*WorkspaceControl, error) {
	if deps.Catalog == nil || deps.Registry == nil || deps.Gate == nil {
		return nil, fmt.Errorf("%w: the workspace tools need a catalog, a registry and the tool gate", berrors.ErrInvalidToolCall)
	}
	return &WorkspaceControl{deps: deps}, nil
}

// List returns the registered workspaces, in the order of the catalog.
func (u *WorkspaceControl) List(ctx context.Context) ([]outbound.WorkspaceRef, error) {
	refs, err := u.deps.Catalog.ListWorkspaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	return refs, nil
}

// workspaceCreateArgs are the arguments of a registration as the gate describes and the run executes them: the folder the model
// named, the repository root it resolved to, and the name the workspace gets.
type workspaceCreateArgs struct {
	Path string `json:"path"`
	Root string `json:"root"`
	Name string `json:"name"`
}

// Create registers the repository that holds path as a workspace named name (the folder name when name is blank). Before it asks,
// it refuses a path that is not absolute, a folder in no repository, a repository that is or contains the data or home folder,
// or lies inside the data folder, and a repository already registered. The gate then asks for the exact registration; the run
// checks the root again and registers only the root the user approved.
func (u *WorkspaceControl) Create(ctx context.Context, botID string, path string, name string) (outbound.WorkspaceRef, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return outbound.WorkspaceRef{}, fmt.Errorf("%w: path must be an absolute folder", berrors.ErrInvalidToolCall)
	}
	clean := filepath.Clean(path)
	root, err := u.deps.Registry.ResolveRoot(ctx, clean)
	if err != nil {
		return outbound.WorkspaceRef{}, fmt.Errorf("%w: %w", berrors.ErrInvalidToolCall, err)
	}
	if err := models.CheckWorkspacePath(root, u.deps.Policy); err != nil {
		return outbound.WorkspaceRef{}, fmt.Errorf("check the folder: %w", err)
	}
	if err := u.checkNotRegistered(ctx, root); err != nil {
		return outbound.WorkspaceRef{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = filepath.Base(root)
	}
	canonical, err := json.Marshal(workspaceCreateArgs{Path: clean, Root: root, Name: name})
	if err != nil {
		return outbound.WorkspaceRef{}, fmt.Errorf("encode the registration: %w", err)
	}
	headline := "Register the workspace " + name + " at " + root
	call, err := buildControlCall(botID, "workspaces:create:"+digestScopePart(root), headline, canonical)
	if err != nil {
		return outbound.WorkspaceRef{}, err
	}
	var registered outbound.WorkspaceRef
	_, err = u.deps.Gate.Run(ctx, call, func(ctx context.Context) (string, error) {
		var executed workspaceCreateArgs
		if err := json.Unmarshal(canonical, &executed); err != nil {
			return "", fmt.Errorf("decode the registration: %w", err)
		}
		// The root is resolved again: a folder that now resolves elsewhere is not the one the user approved.
		now, err := u.deps.Registry.ResolveRoot(ctx, executed.Path)
		if err != nil {
			return "", fmt.Errorf("%w: %w", berrors.ErrInvalidToolCall, err)
		}
		if now != executed.Root {
			return "", fmt.Errorf("%w: %s moved to %s since it was approved; nothing was registered", berrors.ErrInvalidToolCall, executed.Path, now)
		}
		if err := models.CheckWorkspacePath(now, u.deps.Policy); err != nil {
			return "", fmt.Errorf("check the folder: %w", err)
		}
		ref, err := u.deps.Registry.Register(ctx, executed.Root, executed.Name)
		if err != nil {
			return "", fmt.Errorf("register workspace: %w", err)
		}
		registered = ref
		return "", nil
	})
	if err != nil {
		return outbound.WorkspaceRef{}, err
	}
	return registered, nil
}

// checkNotRegistered refuses a root that a workspace already has, before anything is asked.
func (u *WorkspaceControl) checkNotRegistered(ctx context.Context, root string) error {
	refs, err := u.deps.Catalog.ListWorkspaces(ctx)
	if err != nil {
		return fmt.Errorf("list workspaces: %w", err)
	}
	for _, ref := range refs {
		if ref.Path == root {
			return fmt.Errorf("%w: %s is already registered as %s", berrors.ErrInvalidToolCall, root, ref.Name)
		}
	}
	return nil
}
