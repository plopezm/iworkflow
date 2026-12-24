package bots_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

func TestNotifyToolStoresANotificationForTheBot(t *testing.T) {
	f := newSchFixture(t, false)
	bot, err := models.NewBot("alpha", models.BotSpec{
		Name: "alpha", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/alpha", Toolsets: []models.Toolset{models.ToolNotify},
	})
	require.NoError(t, err)
	registry := application.NewToolRegistry(tools.NewNotifyTools(f.notify))
	tool := registry.For(context.Background(), bot)[0]
	require.Equal(t, "notify", tool.Name())

	out, err := callTool(t, tool, map[string]any{"title": "Inbox", "body": "3 urgent messages\nsee the list"})
	require.NoError(t, err)
	assert.Contains(t, out, "notification saved")

	mine, err := f.notes.Execute(context.Background(), "alpha", 10)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, "Inbox", mine[0].Title())
	assert.Equal(t, "3 urgent messages\nsee the list", mine[0].Body())

	theirs, err := f.notes.Execute(context.Background(), "beta", 10)
	require.NoError(t, err)
	assert.Empty(t, theirs)
}

func TestNotifyToolRefusesWhatItCannotStore(t *testing.T) {
	f := newSchFixture(t, false)
	bot, err := models.NewBot("alpha", models.BotSpec{
		Name: "alpha", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/alpha", Toolsets: []models.Toolset{models.ToolNotify},
	})
	require.NoError(t, err)
	tool := application.NewToolRegistry(tools.NewNotifyTools(f.notify)).For(context.Background(), bot)[0]

	_, err = callTool(t, tool, map[string]any{"title": "", "body": "x"})
	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrInvalidNotification)
	_, err = callTool(t, tool, map[string]any{"title": "t", "body": strings.Repeat("b", 4001)})
	assert.ErrorIs(t, err, berrors.ErrInvalidNotification)
	_, err = tool.Execute(context.Background(), []byte(`{"title":`))
	require.Error(t, err)

	mine, err := f.notes.Execute(context.Background(), "alpha", 10)
	require.NoError(t, err)
	assert.Empty(t, mine)
}
