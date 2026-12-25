package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/presentation/state"
)

func TestBtwPathsAreTheRoutesOfTheTask(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/tasks/t1/btw", state.BtwPath("t1"))
}

func TestComposerViewHasNoBtwUnlessTheRuntimeSaysSo(t *testing.T) {
	t.Parallel()
	view := state.NewComposerView("s", "t1", state.Transcript{})

	assert.False(t, view.CanBtw, "the builder defaults to no btw")
	assert.True(t, view.WithBtw(true).CanBtw)
	assert.False(t, view.WithBtw(false).CanBtw)
}
