package persistence

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

var _ outbound.KnowledgeJobStore = (*Repository)(nil)

// SaveKnowledgeJob stores a source whose ingest starts. A source already pending is left as it is.
func (r *Repository) SaveKnowledgeJob(ctx context.Context, job outbound.PendingKnowledgeJob) error {
	if err := r.queries.SaveKnowledgeJob(ctx, gen.SaveKnowledgeJobParams{BotID: job.BotID, Locator: job.Locator, Path: job.Path}); err != nil {
		return fmt.Errorf("save knowledge job: %w", err)
	}
	return nil
}

// DeleteKnowledgeJob removes the pending row of a source whose ingest ended.
func (r *Repository) DeleteKnowledgeJob(ctx context.Context, botID string, locator string) error {
	if err := r.queries.DeleteKnowledgeJob(ctx, gen.DeleteKnowledgeJobParams{BotID: botID, Locator: locator}); err != nil {
		return fmt.Errorf("delete knowledge job: %w", err)
	}
	return nil
}

// ListKnowledgeJobs lists the sources whose ingest has not finished, in locator order.
func (r *Repository) ListKnowledgeJobs(ctx context.Context) ([]outbound.PendingKnowledgeJob, error) {
	rows, err := r.queries.ListKnowledgeJobs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list knowledge jobs: %w", err)
	}
	list := make([]outbound.PendingKnowledgeJob, 0, len(rows))
	for _, row := range rows {
		list = append(list, outbound.PendingKnowledgeJob{BotID: row.BotID, Path: row.Path, Locator: row.Locator})
	}
	return list, nil
}
