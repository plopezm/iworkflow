package application

import "context"

// RunScope is the conversation a tool call runs in: the bot, and the session the run records its messages in.
type RunScope struct {
	BotID     string
	SessionID string
}

// runScopeKey is the context key of the RunScope of a run.
type runScopeKey struct{}

// WithRunScope returns ctx carrying the conversation of a run. RunBot sets it before the model is called, so every tool
// call of the run can tell which conversation it belongs to. It carries data only, never a service.
func WithRunScope(ctx context.Context, scope RunScope) context.Context {
	return context.WithValue(ctx, runScopeKey{}, scope)
}

// RunScopeOf returns the conversation of the run that ctx belongs to. It reports false when no run set one.
func RunScopeOf(ctx context.Context) (RunScope, bool) {
	scope, ok := ctx.Value(runScopeKey{}).(RunScope)
	return scope, ok
}
