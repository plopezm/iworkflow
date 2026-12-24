// Package persistence implements the node repository port on SQLite through sqlc.
package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/models"
	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
	"iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/persistence/gen"
)

// sqliteConstraintUnique is the extended result code SQLite reports for a UNIQUE violation.
const sqliteConstraintUnique int = 2067

// timeLayout has a fixed number of fractional digits: the column is ordered as text, and RFC3339Nano trims zeros, so
// ".5Z" would sort after ".52Z".
const timeLayout string = "2006-01-02T15:04:05.000000000Z"

// NodeRepository stores the nodes in the relay_nodes table.
type NodeRepository struct {
	queries *gen.Queries
}

var _ outbound.NodeRepository = (*NodeRepository)(nil)

// NewNodeRepository builds the repository on an open database.
func NewNodeRepository(db *sql.DB) *NodeRepository {
	return &NodeRepository{queries: gen.New(db)}
}

// List returns the nodes in registration order.
func (r *NodeRepository) List(ctx context.Context) ([]models.Node, error) {
	rows, err := r.queries.ListNodes(ctx)
	if err != nil {
		return nil, repositoryError(err)
	}
	nodes := make([]models.Node, 0, len(rows))
	for _, row := range rows {
		node, err := toNode(row)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

// Get returns one node or ErrNotFound.
func (r *NodeRepository) Get(ctx context.Context, id string) (models.Node, error) {
	row, err := r.queries.GetNode(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Node{}, nerrors.ErrNotFound
	}
	if err != nil {
		return models.Node{}, repositoryError(err)
	}
	return toNode(row)
}

// Save inserts a node; a repeated name or address is ErrDuplicate.
func (r *NodeRepository) Save(ctx context.Context, node models.Node) error {
	err := r.queries.InsertNode(ctx, gen.InsertNodeParams{
		ID: node.ID(), Name: node.Name(), Address: node.Address(), Fingerprint: node.Fingerprint(),
		Enabled: boolInt(node.Enabled()), CreatedAt: node.CreatedAt().UTC().Format(timeLayout),
	})
	return repositoryError(err)
}

// Delete removes a node or reports ErrNotFound.
func (r *NodeRepository) Delete(ctx context.Context, id string) error {
	changed, err := r.queries.DeleteNode(ctx, id)
	return affected(changed, err)
}

// SetEnabled revokes or restores a node or reports ErrNotFound.
func (r *NodeRepository) SetEnabled(ctx context.Context, id string, enabled bool) error {
	changed, err := r.queries.SetNodeEnabled(ctx, gen.SetNodeEnabledParams{ID: id, Enabled: boolInt(enabled)})
	return affected(changed, err)
}

func toNode(row gen.RelayNode) (models.Node, error) {
	createdAt, err := time.Parse(timeLayout, row.CreatedAt)
	if err != nil {
		return models.Node{}, fmt.Errorf("%w: stored node %s: %w", nerrors.ErrRepository, row.ID, err)
	}
	node, err := models.NewNode(row.ID, row.Name, row.Address, row.Fingerprint, row.Enabled != 0, createdAt)
	if err != nil {
		return models.Node{}, fmt.Errorf("%w: stored node %s: %w", nerrors.ErrRepository, row.ID, err)
	}
	return node, nil
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func affected(changed int64, err error) error {
	if err != nil {
		return repositoryError(err)
	}
	if changed == 0 {
		return nerrors.ErrNotFound
	}
	return nil
}

func repositoryError(err error) error {
	if err == nil {
		return nil
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqliteConstraintUnique {
		return nerrors.ErrDuplicate
	}
	return fmt.Errorf("%w: %w", nerrors.ErrRepository, err)
}
