package symbols_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
)

func TestSearcherRejectsRelativeRoot(t *testing.T) {
	searcher := symbols.NewSearcher(symbols.Config{})

	_, err := searcher.Search(context.Background(), "relative/root", mustQuery(t, "Greeter", 10))
	require.Error(t, err)
}

func TestSearcherStopsWhenContextIsCancelled(t *testing.T) {
	root := newGitRepo(t, map[string]string{"a.go": "package x\n\nfunc Greeter() {}\n"})
	searcher := symbols.NewSearcher(symbols.Config{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := searcher.Search(ctx, root, mustQuery(t, "Greeter", 10))
	require.ErrorIs(t, err, context.Canceled)
}

func TestSearcherHonoursLimit(t *testing.T) {
	root := newGitRepo(t, map[string]string{"a.go": "package x\n\nfunc GreetA() {}\nfunc GreetB() {}\nfunc GreetC() {}\n"})
	searcher := symbols.NewSearcher(symbols.Config{})

	found, err := searcher.Search(context.Background(), root, mustQuery(t, "Greet", 2))
	require.NoError(t, err)
	require.Len(t, found, 2)
}
