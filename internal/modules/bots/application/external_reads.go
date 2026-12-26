package application

import (
	"context"
	"sync/atomic"
)

// externalReadsKey is the context key of the record of one tool call.
type externalReadsKey struct{}

// externalReads is what one tool call noted while it ran.
type externalReads struct{ noted atomic.Bool }

// WithExternalReads returns ctx for one tool call, and a function that reports whether the call noted an external read while it
// ran. The run marks the conversation when it did, on top of the tool's own rule (see outbound.ExternalReader).
func WithExternalReads(ctx context.Context) (context.Context, func() bool) {
	reads := &externalReads{}
	return context.WithValue(ctx, externalReadsKey{}, reads), reads.noted.Load
}

// NoteExternalRead records that the call the context belongs to read external content. A tool calls it while it runs when its
// result depends on what it finds, such as the tools an MCP server lists. Outside a call it does nothing.
func NoteExternalRead(ctx context.Context) {
	if reads, ok := ctx.Value(externalReadsKey{}).(*externalReads); ok {
		reads.noted.Store(true)
	}
}
