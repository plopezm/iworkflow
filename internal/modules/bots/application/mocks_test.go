package application_test

import (
	"context"
	"fmt"
	"sort"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// fakeRepo implements both repositories in memory. When failWith is set every call fails with it before touching state.
type fakeRepo struct {
	bots      map[string]models.Bot
	providers map[string]models.Provider
	failWith  error
	// failDeleteBot makes only DeleteBot fail, after the lookups succeeded.
	failDeleteBot error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{bots: map[string]models.Bot{}, providers: map[string]models.Provider{}}
}

func (f *fakeRepo) ListBots(context.Context) ([]models.Bot, error) {
	if f.failWith != nil {
		return nil, f.failWith
	}
	out := make([]models.Bot, 0, len(f.bots))
	for _, bot := range f.bots {
		out = append(out, bot)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

func (f *fakeRepo) GetBot(_ context.Context, id string) (models.Bot, error) {
	if f.failWith != nil {
		return models.Bot{}, f.failWith
	}
	bot, ok := f.bots[id]
	if !ok {
		return models.Bot{}, berrors.ErrBotNotFound
	}
	return bot, nil
}

func (f *fakeRepo) SaveBot(_ context.Context, bot models.Bot) error {
	if f.failWith != nil {
		return f.failWith
	}
	f.bots[bot.ID()] = bot
	return nil
}

func (f *fakeRepo) UpdateBot(_ context.Context, bot models.Bot) error {
	if f.failWith != nil {
		return f.failWith
	}
	if _, ok := f.bots[bot.ID()]; !ok {
		return berrors.ErrBotNotFound
	}
	f.bots[bot.ID()] = bot
	return nil
}

// RecordDirectory stores real when the bot still has the directory workdir and has no record or the same one, as the repository does.
func (f *fakeRepo) RecordDirectory(_ context.Context, id string, workdir string, real string) (bool, error) {
	if f.failWith != nil {
		return false, f.failWith
	}
	bot, ok := f.bots[id]
	if !ok || bot.Workdir() != workdir || (bot.RealWorkdir() != "" && bot.RealWorkdir() != real) {
		return false, nil
	}
	recorded, err := bot.WithRealWorkdir(real)
	if err != nil {
		return false, err
	}
	f.bots[id] = recorded
	return true, nil
}

func (f *fakeRepo) DeleteBot(_ context.Context, id string) error {
	if f.failWith != nil {
		return f.failWith
	}
	if f.failDeleteBot != nil {
		return f.failDeleteBot
	}
	if _, ok := f.bots[id]; !ok {
		return berrors.ErrBotNotFound
	}
	delete(f.bots, id)
	return nil
}

func (f *fakeRepo) ListProviders(context.Context) ([]models.Provider, error) {
	if f.failWith != nil {
		return nil, f.failWith
	}
	out := make([]models.Provider, 0, len(f.providers))
	for _, provider := range f.providers {
		out = append(out, provider)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

func (f *fakeRepo) GetProvider(_ context.Context, id string) (models.Provider, error) {
	if f.failWith != nil {
		return models.Provider{}, f.failWith
	}
	provider, ok := f.providers[id]
	if !ok {
		return models.Provider{}, berrors.ErrProviderNotFound
	}
	return provider, nil
}

func (f *fakeRepo) SaveProvider(_ context.Context, provider models.Provider) error {
	if f.failWith != nil {
		return f.failWith
	}
	f.providers[provider.ID()] = provider
	return nil
}

func (f *fakeRepo) UpdateProvider(_ context.Context, provider models.Provider) error {
	if f.failWith != nil {
		return f.failWith
	}
	if _, ok := f.providers[provider.ID()]; !ok {
		return berrors.ErrProviderNotFound
	}
	f.providers[provider.ID()] = provider
	return nil
}

func (f *fakeRepo) DeleteProvider(_ context.Context, id string) error {
	if f.failWith != nil {
		return f.failWith
	}
	if _, ok := f.providers[id]; !ok {
		return berrors.ErrProviderNotFound
	}
	for _, bot := range f.bots {
		if bot.Chat().ProviderID == id || bot.Embedding().ProviderID == id {
			return berrors.ErrProviderInUse
		}
	}
	delete(f.providers, id)
	return nil
}

// sequenceIDs hands out b1, b2, ...
type sequenceIDs struct{ n int }

func (s *sequenceIDs) NewID() string {
	s.n++
	return fmt.Sprintf("id%d", s.n)
}
