// Package di is the composition root of the relay_nodes module: it builds the registry, the probe, the clock and the
// use cases, and mounts the settings card.
package di

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/relay_nodes/application"
	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
	"iworkflow/internal/modules/relay_nodes/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/system"
	"iworkflow/internal/modules/relay_nodes/presentation/components"
)

// probeTimeout bounds each node probe, so a hung node never delays the answer about the others.
const probeTimeout time.Duration = 3 * time.Second

// Deps are what the module needs.
type Deps struct {
	DB *sql.DB
	// Identity is the master certificate the probes present. The zero value makes every node unreachable.
	Identity relayproto.Identity
	// Now tells the time; nil means the wall clock.
	Now func() time.Time
	// Logger receives the probe and storage failures of the card; nil discards them.
	Logger *slog.Logger
	// MasterIdentity gives this PC's fingerprint, which the card shows so the user can copy it into each node. The
	// composition root bridges it to the identity the master loaded. Nil means not loaded: the card says so.
	MasterIdentity outbound.MasterIdentity
}

var _ web.Module = (*Module)(nil)

// Module exposes the settings card of the relay nodes, and the list of the nodes for the other modules.
type Module struct {
	handlers *inbound.Handlers
	list     *application.ListNodes
	get      *application.GetNode
}

// NewModule wires the adapters into the use cases and the handlers.
func NewModule(deps Deps) *Module {
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	repo := persistence.NewNodeRepository(deps.DB)
	probe := api.NewProbe(deps.Identity)
	master := deps.MasterIdentity
	if master == nil {
		master = unloadedIdentity{}
	}
	clock := system.NewClock(now)
	ids := system.NewUUIDGenerator()
	list := application.NewListNodes(repo)
	get := application.NewGetNode(repo)

	return &Module{list: list, get: get, handlers: inbound.NewHandlers(inbound.UseCases{
		Add:        application.NewAddNode(repo, ids, clock),
		List:       list,
		Remove:     application.NewRemoveNode(repo),
		SetEnabled: application.NewSetNodeEnabled(repo),
		Check:      application.NewCheckNodes(repo, probe, probeTimeout),
		Master:     application.NewMasterFingerprint(master),
	}).WithLogger(deps.Logger)}
}

// unloadedIdentity stands in for a master identity that was not bridged: it has no fingerprint to show.
type unloadedIdentity struct{}

// Fingerprint always fails: there is no certificate loaded.
func (unloadedIdentity) Fingerprint(context.Context) (string, error) {
	return "", nerrors.ErrMasterIdentityMissing
}

// Nodes is the use case that lists the registered nodes. The composition root reads the enabled ones through it, to
// offer them to the tasks.
func (m *Module) Nodes() *application.ListNodes {
	return m.list
}

// Lookup is the use case that reads one node, with the address and the pinned fingerprint the master dials it with. The
// composition root gives it to the tasks, which dial the nodes they run on.
func (m *Module) Lookup() *application.GetNode {
	return m.get
}

// Routes mounts the settings card endpoints.
func (m *Module) Routes(r chi.Router) {
	m.handlers.Mount(r)
}

// SettingsContent is the content of the relay nodes section of the settings screen.
func (m *Module) SettingsContent() func(ctx context.Context) templ.Component {
	return func(context.Context) templ.Component { return components.NodesPlaceholder() }
}
