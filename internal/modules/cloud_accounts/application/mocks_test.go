package application_test

import (
	"context"
	"sort"
	"sync"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// fakeStore is an in-memory AccountStore. knownBots lists the bots that exist; nil means any bot exists.
type fakeStore struct {
	mu       sync.Mutex
	accounts map[string]models.Account
	knownBot map[string]bool
	anyBot   bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{accounts: map[string]models.Account{}, anyBot: true}
}

func (s *fakeStore) Create(_ context.Context, account models.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.accounts {
		if existing.Alias() == account.Alias() {
			return cerrors.ErrAliasTaken
		}
	}
	s.accounts[account.ID()] = account
	return nil
}

func (s *fakeStore) Get(_ context.Context, id string) (models.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[id]
	if !ok {
		return models.Account{}, cerrors.ErrAccountNotFound
	}
	return account, nil
}

func (s *fakeStore) List(_ context.Context) ([]models.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]models.Account, 0, len(s.accounts))
	for _, account := range s.accounts {
		out = append(out, account)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias() < out[j].Alias() })
	return out, nil
}

func (s *fakeStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.accounts[id]; !ok {
		return cerrors.ErrAccountNotFound
	}
	delete(s.accounts, id)
	return nil
}

func (s *fakeStore) SetConnection(_ context.Context, id string, connected bool, lastError string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[id]
	if !ok {
		return cerrors.ErrAccountNotFound
	}
	s.accounts[id] = account.WithConnection(connected, lastError)
	return nil
}

func (s *fakeStore) SetLastError(_ context.Context, id string, lastError string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[id]
	if !ok {
		return cerrors.ErrAccountNotFound
	}
	s.accounts[id] = account.WithConnection(account.Connected(), lastError)
	return nil
}

func (s *fakeStore) SetBots(_ context.Context, id string, botIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[id]
	if !ok {
		return cerrors.ErrAccountNotFound
	}
	for _, bot := range botIDs {
		if !s.anyBot && !s.knownBot[bot] {
			return cerrors.ErrBotNotFound
		}
	}
	updated, err := account.WithBots(botIDs)
	if err != nil {
		return err
	}
	s.accounts[id] = updated
	return nil
}

func (s *fakeStore) ListForBot(_ context.Context, botID string) ([]models.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []models.Account
	for _, account := range s.accounts {
		for _, bot := range account.BotIDs() {
			if bot == botID {
				out = append(out, account)
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias() < out[j].Alias() })
	return out, nil
}

// fakeVault is an in-memory SecretVault. Setting putErr or getErr makes every call fail with that error.
type fakeVault struct {
	mu        sync.Mutex
	items     map[string]string
	putErr    error
	getErr    error
	deleteErr error
	puts      int
}

func newFakeVault() *fakeVault {
	return &fakeVault{items: map[string]string{}}
}

func vaultKey(accountID string, kind outbound.SecretKind) string {
	return accountID + "/" + string(kind)
}

func (v *fakeVault) Put(_ context.Context, accountID string, kind outbound.SecretKind, value string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.putErr != nil {
		return v.putErr
	}
	v.puts++
	v.items[vaultKey(accountID, kind)] = value
	return nil
}

func (v *fakeVault) Get(_ context.Context, accountID string, kind outbound.SecretKind) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.getErr != nil {
		return "", v.getErr
	}
	value, ok := v.items[vaultKey(accountID, kind)]
	if !ok {
		return "", cerrors.ErrSecretNotFound
	}
	return value, nil
}

func (v *fakeVault) DeleteAccount(_ context.Context, accountID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.deleteErr != nil {
		return v.deleteErr
	}
	for _, kind := range []outbound.SecretKind{outbound.SecretClientSecret, outbound.SecretToken, outbound.SecretPassword} {
		delete(v.items, vaultKey(accountID, kind))
	}
	return nil
}

// Kinds lists the secret kinds the account holds, for assertions.
func (v *fakeVault) Kinds(accountID string) []outbound.SecretKind {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []outbound.SecretKind
	for _, kind := range []outbound.SecretKind{outbound.SecretClientSecret, outbound.SecretToken, outbound.SecretPassword} {
		if _, ok := v.items[vaultKey(accountID, kind)]; ok {
			out = append(out, kind)
		}
	}
	return out
}

// fakeOAuth records the flows and refreshes. Refresh runs refresh when set, and counts its calls.
type fakeOAuth struct {
	mu          sync.Mutex
	authURL     string
	authErr     error
	authCalls   int
	lastSecret  string
	completions []outbound.CompleteFunc
	refresh     func(ctx context.Context, account models.Account, clientSecret string, refreshToken string) (models.TokenSet, error)
	refreshes   int
}

func (f *fakeOAuth) Authorize(_ context.Context, _ models.Account, clientSecret string, complete outbound.CompleteFunc) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authCalls++
	f.lastSecret = clientSecret
	if f.authErr != nil {
		return "", f.authErr
	}
	f.completions = append(f.completions, complete)
	return f.authURL, nil
}

func (f *fakeOAuth) Refresh(ctx context.Context, account models.Account, clientSecret string, refreshToken string) (models.TokenSet, error) {
	f.mu.Lock()
	f.refreshes++
	fn := f.refresh
	f.mu.Unlock()
	return fn(ctx, account, clientSecret, refreshToken)
}

func (f *fakeOAuth) refreshCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refreshes
}
