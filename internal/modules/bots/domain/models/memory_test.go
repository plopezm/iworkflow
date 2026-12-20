package models_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

var t0 = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

func TestValidateIDAcceptsOnlySafeFileNames(t *testing.T) {
	valid := []string{"b1", "ABC-def_09", strings.Repeat("x", 64)}
	for _, id := range valid {
		assert.NoError(t, models.ValidateID(id), "id %q", id)
	}
	invalid := []string{
		"", "../x", "a/b", "..", ".", "/etc/passwd", "a\\b", "a b", "a.b", "x.db", "a\x00b",
		strings.Repeat("x", 65), "ñandu",
	}
	for _, id := range invalid {
		err := models.ValidateID(id)
		assert.ErrorIs(t, err, berrors.ErrInvalidID, "id %q", id)
	}
}

func TestNewBotRejectsUnsafeIDs(t *testing.T) {
	spec := models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: "/work",
	}
	for _, id := range []string{"../x", "a/b", "..", "/abs", ""} {
		_, err := models.NewBot(id, spec)
		assert.ErrorIs(t, err, berrors.ErrInvalidBot, "id %q", id)
		assert.ErrorIs(t, err, berrors.ErrInvalidID, "id %q", id)
	}
	_, err := models.NewBot("ok-1", spec)
	assert.NoError(t, err)
}

func TestNewMemoryValidatesAndTrims(t *testing.T) {
	memory, err := models.NewMemory("m1", "  El cliente prefiere correo.  ", t0)
	require.NoError(t, err)
	assert.Equal(t, "El cliente prefiere correo.", memory.Content())
	assert.Equal(t, t0, memory.CreatedAt())
	assert.Equal(t, t0, memory.UpdatedAt())

	_, err = models.NewMemory("m2", "   ", t0)
	assert.ErrorIs(t, err, berrors.ErrInvalidMemory)

	_, err = models.NewMemory("m3", strings.Repeat("é", 20001), t0)
	assert.ErrorIs(t, err, berrors.ErrInvalidMemory)

	_, err = models.NewMemory("../m4", "algo", t0)
	assert.ErrorIs(t, err, berrors.ErrInvalidID)
}

func TestReviseKeepsCreationTime(t *testing.T) {
	memory, err := models.NewMemory("m1", "primero", t0)
	require.NoError(t, err)
	later := t0.Add(time.Hour)
	revised, err := memory.Revise("segundo", later)
	require.NoError(t, err)
	assert.Equal(t, "segundo", revised.Content())
	assert.Equal(t, t0, revised.CreatedAt(), "the creation time never changes")
	assert.Equal(t, later, revised.UpdatedAt())
	assert.Equal(t, "primero", memory.Content(), "the original value is untouched")
}

func TestNewSessionAndMessageValidateTheirFields(t *testing.T) {
	session, err := models.NewSession("s1", models.SessionCron, t0)
	require.NoError(t, err)
	assert.Equal(t, models.SessionCron, session.Kind())

	_, err = models.NewSession("s1", models.SessionKind("otro"), t0)
	assert.ErrorIs(t, err, berrors.ErrInvalidSession)

	message, err := models.NewMessage("s1", models.SessionChat, models.RoleUser, "hola", t0)
	require.NoError(t, err)
	assert.Equal(t, "s1", message.SessionID())
	assert.Equal(t, "hola", message.Content())

	_, err = models.NewMessage("s1", models.SessionChat, models.Role("root"), "hola", t0)
	assert.True(t, errors.Is(err, berrors.ErrInvalidSession))

	_, err = models.NewMessage("s1", models.SessionChat, models.RoleUser, "  ", t0)
	assert.ErrorIs(t, err, berrors.ErrInvalidSession)
}
