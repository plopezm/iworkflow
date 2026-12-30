package outbound

import "context"

// PendingKnowledgeJob is a knowledge source whose ingest has not finished: the bot it belongs to, the path the user chose, and the
// locator the path was judged to. One row per bot and locator: the same source is never pending twice.
type PendingKnowledgeJob struct {
	BotID   string
	Path    string
	Locator string
}

// KnowledgeJobStore keeps the ingests that have not finished, so a restarted app resumes them. An ingest is stored when it starts
// and removed when it ends; one that the shutdown interrupts stays stored.
type KnowledgeJobStore interface {
	SaveKnowledgeJob(ctx context.Context, job PendingKnowledgeJob) error
	DeleteKnowledgeJob(ctx context.Context, botID string, locator string) error
	ListKnowledgeJobs(ctx context.Context) ([]PendingKnowledgeJob, error)
}
