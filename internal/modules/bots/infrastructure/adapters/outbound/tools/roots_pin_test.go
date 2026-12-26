package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// unusedDataFolder is a data folder no test directory is in or holds, for the tests that do not concern it.
const unusedDataFolder string = "/nonexistent-iwf-data"

// pinnedBots serves one bot and records its directory on first use, as the repository does. It keeps the record in the bot it
// serves; refuse makes the record fail.
type pinnedBots struct {
	outbound.BotRepository
	bot     models.Bot
	refuse  bool
	records int
}

// GetBot returns the bot when the id matches.
func (p *pinnedBots) GetBot(_ context.Context, id string) (models.Bot, error) {
	if id != p.bot.ID() {
		return models.Bot{}, berrors.ErrBotNotFound
	}
	return p.bot, nil
}

// RecordDirectory stores real when the bot still has the directory workdir and no record or the same one.
func (p *pinnedBots) RecordDirectory(_ context.Context, id string, workdir string, real string) (bool, error) {
	p.records++
	if p.refuse || id != p.bot.ID() || workdir != p.bot.Workdir() || (p.bot.RealWorkdir() != "" && p.bot.RealWorkdir() != real) {
		return false, nil
	}
	pinned, err := p.bot.WithRealWorkdir(real)
	if err != nil {
		return false, err
	}
	p.bot = pinned
	return true, nil
}

// newPinnedBot builds bot b1 in dir with the record given (empty for a bot saved before the record existed).
func newPinnedBot(t *testing.T, dir string, record string) *pinnedBots {
	t.Helper()
	bot, err := models.NewBot("b1", models.BotSpec{Name: "Bot", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: dir})
	require.NoError(t, err)
	bot, err = bot.WithRealWorkdir(record)
	require.NoError(t, err)
	return &pinnedBots{bot: bot}
}

// realDir returns a fresh directory whose path is already resolved.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

// TestBotRootsGrantTheRecordedDirectory: a directory that still resolves to its record is the bot's root, at that real path.
func TestBotRootsGrantTheRecordedDirectory(t *testing.T) {
	dir := realDir(t)
	bots := newPinnedBot(t, dir, dir)

	root, err := NewBotRoots(bots, unusedDataFolder)(context.Background(), "b1")

	require.NoError(t, err)
	assert.Equal(t, dir, root)
}

// TestBotRootsFollowALinkSavedAsTheDirectory: a directory that was already a link when saved keeps working, at the folder it
// led to when saved.
func TestBotRootsFollowALinkSavedAsTheDirectory(t *testing.T) {
	target := realDir(t)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(target, link))
	bots := newPinnedBot(t, link, target)

	root, err := NewBotRoots(bots, unusedDataFolder)(context.Background(), "b1")

	require.NoError(t, err)
	assert.Equal(t, target, root)
}

// TestBotRootsRefuseADirectoryReplacedByALink: a folder replaced by a link to another folder grants nothing, and the error asks
// the user to save the bot again.
func TestBotRootsRefuseADirectoryReplacedByALink(t *testing.T) {
	base := realDir(t)
	dir := filepath.Join(base, "bot")
	other := filepath.Join(base, "workspace")
	require.NoError(t, os.Mkdir(dir, 0o755))
	require.NoError(t, os.Mkdir(other, 0o755))
	bots := newPinnedBot(t, dir, dir)
	require.NoError(t, os.Rename(dir, dir+".moved"))
	require.NoError(t, os.Symlink(other, dir))

	root, err := NewBotRoots(bots, unusedDataFolder)(context.Background(), "b1")

	require.ErrorIs(t, err, ErrBotDirectoryChanged)
	assert.Empty(t, root)
	assert.Contains(t, err.Error(), "save the bot again")
	assert.Equal(t, 0, bots.records, "a changed directory is never recorded")
}

// TestBotRootsRecordTheDirectoryOfABotWithoutARecordOnFirstUse: a bot saved before the record existed takes the real path of its
// directory on first use, and the directory is granted.
func TestBotRootsRecordTheDirectoryOfABotWithoutARecordOnFirstUse(t *testing.T) {
	dir := realDir(t)
	bots := newPinnedBot(t, dir, "")

	root, err := NewBotRoots(bots, unusedDataFolder)(context.Background(), "b1")

	require.NoError(t, err)
	assert.Equal(t, dir, root)
	assert.Equal(t, dir, bots.bot.RealWorkdir(), "the first use records the directory")
	assert.Equal(t, 1, bots.records)
}

// TestBotRootsRefuseAMissingDirectory: a directory that does not exist grants nothing and records nothing.
func TestBotRootsRefuseAMissingDirectory(t *testing.T) {
	dir := filepath.Join(realDir(t), "missing")
	bots := newPinnedBot(t, dir, "")

	root, err := NewBotRoots(bots, unusedDataFolder)(context.Background(), "b1")

	require.Error(t, err)
	assert.Empty(t, root)
	assert.Contains(t, err.Error(), "is missing", "a missing directory says so")
	assert.NotContains(t, err.Error(), "changed since", "a missing directory did not change: it is gone")
	assert.ErrorIs(t, err, ErrBotDirectoryMissing)
	assert.Equal(t, 0, bots.records)
}

// TestBotRootsRefuseWhenTheFirstUseRecordIsNotStored: when the record is not stored (the directory changed meanwhile), the
// directory grants nothing.
func TestBotRootsRefuseWhenTheFirstUseRecordIsNotStored(t *testing.T) {
	dir := realDir(t)
	bots := newPinnedBot(t, dir, "")
	bots.refuse = true

	root, err := NewBotRoots(bots, unusedDataFolder)(context.Background(), "b1")

	require.True(t, errors.Is(err, ErrBotDirectoryChanged), "%v", err)
	assert.Empty(t, root)
}

// TestBotRootsRefuseADirectoryThatHoldsOrIsInsideTheDataFolder: a directory that holds the data folder, is it or lies inside it grants
// nothing and records nothing, whether the bot was saved before the folder rule or with a record. The error asks the user to change
// the directory and save the bot.
func TestBotRootsRefuseADirectoryThatHoldsOrIsInsideTheDataFolder(t *testing.T) {
	base := realDir(t)
	dataDir := filepath.Join(base, "iwf")
	inside := filepath.Join(dataDir, "bot")
	require.NoError(t, os.MkdirAll(inside, 0o755))
	cases := map[string]string{"holds the data folder": base, "is the data folder": dataDir, "is inside the data folder": inside}
	for name, dir := range cases {
		for _, record := range []string{"", dir} {
			t.Run(name, func(t *testing.T) {
				bots := newPinnedBot(t, dir, record)

				root, err := NewBotRoots(bots, dataDir)(context.Background(), "b1")

				require.ErrorIs(t, err, berrors.ErrInvalidBot)
				assert.Empty(t, root)
				assert.Contains(t, err.Error(), "change the bot's directory and save the bot")
				assert.Equal(t, 0, bots.records, "a refused directory is never recorded")
			})
		}
	}
}

// TestBotRootsReportAMissingBot: an unknown bot keeps its error.
func TestBotRootsReportAMissingBot(t *testing.T) {
	bots := newPinnedBot(t, realDir(t), "")

	_, err := NewBotRoots(bots, unusedDataFolder)(context.Background(), "other")

	require.ErrorIs(t, err, berrors.ErrBotNotFound)
}
