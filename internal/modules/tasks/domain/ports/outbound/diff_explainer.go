package outbound

import "context"

// DiffExplainer answers one prompt with an ephemeral agent run in the directory of a task, using the default model
// of the workspace. It owns no conversation: every call is independent, and it returns the final text of the run.
type DiffExplainer interface {
	Explain(ctx context.Context, dir string, prompt string) (string, error)
}
