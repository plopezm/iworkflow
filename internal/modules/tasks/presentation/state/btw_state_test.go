package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestBtwTokensLabelUsesADecimalCommaAndThousands(t *testing.T) {
	t.Parallel()
	cases := []struct {
		tokens int
		want   string
	}{
		{0, "0"},
		{850, "850"},
		{1000, "1,0k"},
		{1200, "1,2k"},
		{15400, "15,4k"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, state.BtwTokensLabel(tc.tokens), "tokens %d", tc.tokens)
	}
}

func TestBtwThreadCountsAQuestionAndAnAnswerPerTurn(t *testing.T) {
	t.Parallel()
	thread := state.BtwThreadView{TaskID: "t1", Turns: []state.BtwTurnView{{Question: "a"}, {Question: "b"}}}

	assert.Equal(t, 4, thread.MessageCount())
	assert.False(t, thread.Empty())
	assert.True(t, state.BtwThreadView{TaskID: "t1"}.Empty(), "no turns means there is no thread to show")
}

func TestBtwThreadHasAnswerLooksAtEveryTurn(t *testing.T) {
	t.Parallel()
	answered := state.BtwThreadView{Turns: []state.BtwTurnView{{Answer: "x", Status: state.BtwDone}, {Status: state.BtwFailed}}}
	bare := state.BtwThreadView{Turns: []state.BtwTurnView{{Question: "q", Status: state.BtwStreaming}}}

	assert.True(t, answered.HasAnswer())
	assert.False(t, bare.HasAnswer())
}

func TestBtwPathsAreTheRoutesOfTheTask(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/tasks/t1/btw", state.BtwPath("t1"))
	assert.Equal(t, "btw-thread-t1", state.BtwThreadID("t1"))
}

func TestBtwThreadPollAndDiscardFallBackToTheRoutes(t *testing.T) {
	t.Parallel()
	bare := state.BtwThreadView{TaskID: "t1"}
	assert.Equal(t, "/tasks/t1/btw", bare.Poll())
	assert.Equal(t, "/tasks/t1/btw", bare.Discard())

	set := state.BtwThreadView{TaskID: "t1", PollPath: "/poll", DiscardPath: "/drop"}
	assert.Equal(t, "/poll", set.Poll())
	assert.Equal(t, "/drop", set.Discard())
}

func TestComposerViewHasNoBtwUnlessTheRuntimeSaysSo(t *testing.T) {
	t.Parallel()
	view := state.NewComposerView("s", "t1", state.Transcript{})

	assert.False(t, view.CanBtw, "the builder defaults to no btw")
	assert.True(t, view.WithBtw(true).CanBtw)
	assert.False(t, view.WithBtw(false).CanBtw)
}
