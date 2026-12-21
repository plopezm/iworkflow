package di

import (
	"fmt"

	"iworkflow/internal/core/guard"
)

// newInMemoryGuard builds the guard that authorizes the file and command actions of the bots, with the in-memory
// permission store and auditor from core/guard. This is the first implementation: grants, pending requests and audit
// records last only while the process runs. A persistent store or auditor replaces them here, behind this constructor,
// without changing the tools.
func newInMemoryGuard(roots guard.RootLookup) (*guard.Guard, guard.Auditor, error) {
	store, err := guard.NewMemoryStore(systemClock{}, uuidGenerator{})
	if err != nil {
		return nil, nil, fmt.Errorf("in-memory permission store: %w", err)
	}
	auditor := guard.NewMemoryAuditor()
	g, err := guard.NewGuard(guard.Config{Roots: roots, Store: store, Auditor: auditor, Clock: systemClock{}})
	if err != nil {
		return nil, nil, fmt.Errorf("guard: %w", err)
	}
	return g, auditor, nil
}

// newCommandExecutor builds the executor that runs the bots' commands on top of g. It uses the operating-system sandboxes
// this platform has; without one, every command needs a grant from g.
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
