package models_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

var changeAt = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

func TestNewChangeAcceptsOneValidShapePerAction(t *testing.T) {
	tests := []struct {
		name   string
		spec   models.ChangeSpec
		wantOK bool
	}{
		{"create stores only the after state", models.ChangeSpec{
			ID: "c1", Entity: models.EntityMemory, Key: "m1", Action: models.ActionCreate, Actor: models.ActorBot,
			After: `{"id":"m1"}`,
		}, true},
		{"update stores both states", models.ChangeSpec{
			ID: "c1", Entity: models.EntitySkill, Key: "weather", Action: models.ActionUpdate, Actor: models.ActorUser,
			Before: `{"name":"weather"}`, After: `{"name":"weather","description":"new"}`,
		}, true},
		{"delete stores only the before state", models.ChangeSpec{
			ID: "c1", Entity: models.EntityMemory, Key: "m1", Action: models.ActionDelete, Actor: models.ActorUser,
			Before: `{"id":"m1"}`,
		}, true},
		{"a revert names the change it reverts", models.ChangeSpec{
			ID: "c2", Entity: models.EntityMemory, Key: "m1", Action: models.ActionDelete, Actor: models.ActorUser,
			Before: `{"id":"m1"}`, Reverts: "c1",
		}, true},
		{"create with a before state is refused", models.ChangeSpec{
			ID: "c1", Entity: models.EntityMemory, Key: "m1", Action: models.ActionCreate, Actor: models.ActorBot,
			Before: `{"id":"m1"}`, After: `{"id":"m1"}`,
		}, false},
		{"update without a before state is refused", models.ChangeSpec{
			ID: "c1", Entity: models.EntityMemory, Key: "m1", Action: models.ActionUpdate, Actor: models.ActorBot,
			After: `{"id":"m1"}`,
		}, false},
		{"delete with an after state is refused", models.ChangeSpec{
			ID: "c1", Entity: models.EntityMemory, Key: "m1", Action: models.ActionDelete, Actor: models.ActorBot,
			Before: `{"id":"m1"}`, After: `{"id":"m1"}`,
		}, false},
		{"unknown entity is refused", models.ChangeSpec{
			ID: "c1", Entity: "file", Key: "m1", Action: models.ActionCreate, Actor: models.ActorBot, After: `{}`,
		}, false},
		{"unknown action is refused", models.ChangeSpec{
			ID: "c1", Entity: models.EntityMemory, Key: "m1", Action: "rename", Actor: models.ActorBot, After: `{}`,
		}, false},
		{"unknown actor is refused", models.ChangeSpec{
			ID: "c1", Entity: models.EntityMemory, Key: "m1", Action: models.ActionCreate, Actor: "cron", After: `{}`,
		}, false},
		{"empty key is refused", models.ChangeSpec{
			ID: "c1", Entity: models.EntityMemory, Action: models.ActionCreate, Actor: models.ActorBot, After: `{}`,
		}, false},
		{"unsafe id is refused", models.ChangeSpec{
			ID: "../c1", Entity: models.EntityMemory, Key: "m1", Action: models.ActionCreate, Actor: models.ActorBot, After: `{}`,
		}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			change, err := models.NewChange(tc.spec, changeAt)
			if !tc.wantOK {
				require.Error(t, err)
				assert.True(t, errors.Is(err, berrors.ErrInvalidChange))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.spec.ID, change.ID())
			assert.Equal(t, tc.spec.Entity, change.Entity())
			assert.Equal(t, tc.spec.Key, change.Key())
			assert.Equal(t, tc.spec.Action, change.Action())
			assert.Equal(t, tc.spec.Actor, change.Actor())
			assert.Equal(t, tc.spec.Before, change.Before())
			assert.Equal(t, tc.spec.After, change.After())
			assert.Equal(t, tc.spec.Reverts, change.Reverts())
			assert.Equal(t, changeAt, change.At())
			assert.False(t, change.Reverted(), "a new change is not reverted yet")
		})
	}
}

func TestChangeMarkRevertedOnce(t *testing.T) {
	change, err := models.NewChange(models.ChangeSpec{
		ID: "c1", Entity: models.EntityMemory, Key: "m1", Action: models.ActionCreate, Actor: models.ActorBot, After: `{}`,
	}, changeAt)
	require.NoError(t, err)

	marked, err := change.MarkReverted("c2")
	require.NoError(t, err)
	assert.True(t, marked.Reverted())
	assert.Equal(t, "c2", marked.RevertedBy())
	assert.False(t, change.Reverted(), "the receiver is not changed")

	_, err = marked.MarkReverted("c3")
	require.Error(t, err)
	assert.True(t, errors.Is(err, berrors.ErrChangeReverted), "a change is reverted at most once")
}

func TestRestoreChangeKeepsTheRevertedMark(t *testing.T) {
	change, err := models.RestoreChange(models.ChangeSpec{
		ID: "c1", Entity: models.EntitySkill, Key: "weather", Action: models.ActionUpdate, Actor: models.ActorBot,
		Before: `{"a":1}`, After: `{"a":2}`,
	}, "c9", changeAt)
	require.NoError(t, err)
	assert.True(t, change.Reverted())
	assert.Equal(t, "c9", change.RevertedBy())
}
