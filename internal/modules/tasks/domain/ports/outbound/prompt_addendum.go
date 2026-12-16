package outbound

import "context"

// PromptAddendum gives the text appended to the prompts the user sends to the agent of a task, such as an instruction
// the work summaries rely on. An empty text appends nothing.
type PromptAddendum interface {
	Addendum(ctx context.Context) string
}
