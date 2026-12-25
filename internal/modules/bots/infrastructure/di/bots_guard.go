package di

import (
	"database/sql"
	"fmt"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// newGuard builds the guard that authorizes the file and command actions of the bots. Its grants and pending requests
// live in the main database (persistence.PermissionStore), so a grant survives a restart and a request stays listed
// until the user decides it. Its audit trail lives there too (persistence.GuardAudit) and is never pruned, so every
// decision stays recorded after its request is pruned. extra lists the workspaces the user assigned to each bot; nil
// assigns none. denied lists the directories no path action reaches (see guard.Config.Denied); the data folder is one of them.
//
// The store is returned too: the permissions screen reads it, and the decisions it records go through g.
func newGuard(db *sql.DB, roots guard.RootLookup, extra guard.ExtraRootLookup, denied ...string) (*guard.Guard, guard.Auditor, *persistence.PermissionStore, error) {
	store, err := persistence.NewPermissionStore(db, systemClock{}, uuidGenerator{})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("permission store: %w", err)
	}
	auditor := persistence.NewGuardAudit(db)
	g, err := guard.NewGuard(guard.Config{Roots: roots, Store: store, Auditor: auditor, Clock: systemClock{}, Extra: extra, Denied: denied})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("guard: %w", err)
	}
	return g, auditor, store, nil
}

// newIngestGuard builds the guard that reads the files of the knowledge sources. It judges paths by the same roots and assignments as
// g, but a path it does not allow is refused rather than asked: the store reports no grant and starts no request (see
// tools.NoPromptPermissions). Its audit trail is the one of g.
func newIngestGuard(store guard.PermissionStore, roots guard.RootLookup, extra guard.ExtraRootLookup, auditor guard.Auditor, denied ...string) (*guard.Guard, error) {
	g, err := guard.NewGuard(guard.Config{Roots: roots, Store: tools.NoPromptPermissions(store), Auditor: auditor, Clock: systemClock{}, Extra: extra, Denied: denied})
	if err != nil {
		return nil, fmt.Errorf("ingest guard: %w", err)
	}
	return g, nil
}

// newCommandExecutor builds the executor that runs the bots' commands on top of g. It uses the operating-system sandboxes
// this platform has; without one, every command needs a grant from g. A sandboxed command does not reach the workspaces the
// user assigned, and the file tools are the only tools meant to. Without a sandbox an approved command is not confined, so it
// can reach them.
func newCommandExecutor(g *guard.Guard, auditor guard.Auditor) (*guard.Executor, error) {
	executor, err := guard.NewExecutor(guard.ExecConfig{
		Guard:     g,
		Auditor:   auditor,
		Clock:     systemClock{},
		IDs:       uuidGenerator{},
		Sandboxes: guard.DefaultSandboxes(),
	})
	if err != nil {
		return nil, fmt.Errorf("command executor: %w", err)
	}
	return executor, nil
}
