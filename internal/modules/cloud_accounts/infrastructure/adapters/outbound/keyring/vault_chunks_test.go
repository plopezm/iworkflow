package keyring

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	zkeyring "github.com/zalando/go-keyring"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// windowsBlobLimit is the largest credential blob Windows Credential Manager stores (go-keyring writes the raw bytes). Every
// entry the vault writes must fit, whatever the size of the secret.
const windowsBlobLimit = 2560

// memKeyring is an in-memory keyring that records the size of every value it stores. allowSets limits how many more writes
// it accepts before it fails them; -1 means no limit.
type memKeyring struct {
	mu        sync.Mutex
	items     map[string]string
	largest   int
	allowSets int
}

func newMemKeyring() *memKeyring {
	return &memKeyring{items: map[string]string{}, allowSets: -1}
}

func (m *memKeyring) backend() backend {
	return backend{
		set: func(_ string, user string, password string) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.allowSets == 0 {
				return errors.New("keyring write refused")
			}
			if m.allowSets > 0 {
				m.allowSets--
			}
			m.items[user] = password
			if len(password) > m.largest {
				m.largest = len(password)
			}
			return nil
		},
		get: func(_ string, user string) (string, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			value, ok := m.items[user]
			if !ok {
				return "", zkeyring.ErrNotFound
			}
			return value, nil
		},
		del: func(_ string, user string) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			if _, ok := m.items[user]; !ok {
				return zkeyring.ErrNotFound
			}
			delete(m.items, user)
			return nil
		},
	}
}

// entriesOf lists the keyring users that hold one secret of an account: the value itself and its chunks.
func (m *memKeyring) entriesOf(accountID string, kind outbound.SecretKind) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := accountID + "/" + string(kind)
	var out []string
	for user := range m.items {
		if user == prefix || strings.HasPrefix(user, prefix+"#") {
			out = append(out, user)
		}
	}
	return out
}

func (m *memKeyring) largestValue() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.largest
}

func (m *memKeyring) limitSets(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.allowSets = n
}

// tenKiB is a secret larger than any single keyring entry the platforms accept, with no repeating period a chunk could mix up.
func tenKiB() string {
	var b strings.Builder
	for i := 0; b.Len() < 10*1024; i++ {
		b.WriteString(strings.Repeat(string(rune('a'+i%26)), 7) + "|")
	}
	return b.String()[:10*1024]
}

func TestTenKiBSecretIsSplitIntoEntriesThatEachFitTheKeyringLimit(t *testing.T) {
	mem := newMemKeyring()
	vault := newVault(mem.backend(), defaultTimeout)
	secret := tenKiB()

	require.NoError(t, vault.Put(context.Background(), "acc-1", outbound.SecretToken, secret))

	assert.Greater(t, len(mem.entriesOf("acc-1", outbound.SecretToken)), 1, "a secret this size is stored in chunks")
	assert.LessOrEqual(t, mem.largestValue(), windowsBlobLimit, "no entry exceeds the Windows credential blob limit")
	got, err := vault.Get(context.Background(), "acc-1", outbound.SecretToken)
	require.NoError(t, err)
	assert.Equal(t, secret, got)
}

func TestOverwritingALargeSecretWithASmallOneLeavesNoStaleChunks(t *testing.T) {
	mem := newMemKeyring()
	vault := newVault(mem.backend(), defaultTimeout)
	ctx := context.Background()
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, tenKiB()))

	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, "small"))

	assert.Equal(t, []string{"acc-1/token"}, mem.entriesOf("acc-1", outbound.SecretToken), "only the value itself remains")
	got, err := vault.Get(ctx, "acc-1", outbound.SecretToken)
	require.NoError(t, err)
	assert.Equal(t, "small", got)
}

func TestOverwritingALargeSecretWithAnotherLargeOneLeavesOnlyItsChunks(t *testing.T) {
	mem := newMemKeyring()
	vault := newVault(mem.backend(), defaultTimeout)
	ctx := context.Background()
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, tenKiB()))
	second := strings.Repeat("second-secret-", 900)
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, second))

	got, err := vault.Get(ctx, "acc-1", outbound.SecretToken)
	require.NoError(t, err)
	assert.Equal(t, second, got)
	entries := mem.entriesOf("acc-1", outbound.SecretToken)
	assert.Greater(t, len(entries), 1)
	assert.LessOrEqual(t, mem.largestValue(), windowsBlobLimit)
	assert.Len(t, entries, expectedEntries(second), "the chunks of the first secret are gone")
}

func TestDeleteAccountRemovesEveryChunkOfEverySecret(t *testing.T) {
	mem := newMemKeyring()
	vault := newVault(mem.backend(), defaultTimeout)
	ctx := context.Background()
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, tenKiB()))
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretClientSecret, tenKiB()))
	require.NoError(t, vault.Put(ctx, "acc-2", outbound.SecretToken, tenKiB()))

	require.NoError(t, vault.DeleteAccount(ctx, "acc-1"))

	assert.Empty(t, mem.entriesOf("acc-1", outbound.SecretToken))
	assert.Empty(t, mem.entriesOf("acc-1", outbound.SecretClientSecret))
	assert.NotEmpty(t, mem.entriesOf("acc-2", outbound.SecretToken), "other accounts keep their chunks")
}

func TestFailedOverwriteKeepsThePreviousSecretReadable(t *testing.T) {
	mem := newMemKeyring()
	vault := newVault(mem.backend(), defaultTimeout)
	ctx := context.Background()
	original := tenKiB()
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, original))
	mem.limitSets(3)

	err := vault.Put(ctx, "acc-1", outbound.SecretToken, strings.Repeat("x", 10*1024))

	require.Error(t, err)
	assert.ErrorIs(t, err, cerrors.ErrKeyringUnavailable)
	got, err := vault.Get(ctx, "acc-1", outbound.SecretToken)
	require.NoError(t, err)
	assert.Equal(t, original, got, "the previous secret is still whole")
	assert.Len(t, mem.entriesOf("acc-1", outbound.SecretToken), expectedEntries(original), "the chunks of the failed write are removed")
}

func TestAValueThatLooksLikeAManifestIsStoredAsItself(t *testing.T) {
	mem := newMemKeyring()
	vault := newVault(mem.backend(), defaultTimeout)
	ctx := context.Background()
	tricky := chunkMarker + "{not a manifest"

	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretClientSecret, tricky))

	got, err := vault.Get(ctx, "acc-1", outbound.SecretClientSecret)
	require.NoError(t, err)
	assert.Equal(t, tricky, got)
}

func TestAChunkThatWasReplacedMakesTheSecretUnreadableInsteadOfWrong(t *testing.T) {
	mem := newMemKeyring()
	vault := newVault(mem.backend(), defaultTimeout)
	ctx := context.Background()
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, tenKiB()))
	for _, user := range mem.entriesOf("acc-1", outbound.SecretToken) {
		if strings.Contains(user, "#") {
			mem.items[user] = strings.Repeat("z", len(mem.items[user]))
			break
		}
	}

	got, err := vault.Get(ctx, "acc-1", outbound.SecretToken)

	assert.ErrorIs(t, err, cerrors.ErrSecretNotFound, "a damaged secret is reported, never returned")
	assert.True(t, got == "", "no partial secret is returned")
}

func TestAnOversizedSecretIsRefusedBeforeAnyWrite(t *testing.T) {
	mem := newMemKeyring()
	vault := newVault(mem.backend(), defaultTimeout)

	err := vault.Put(context.Background(), "acc-1", outbound.SecretToken, strings.Repeat("o", maxSecretBytes+1))

	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
	assert.Empty(t, mem.entriesOf("acc-1", outbound.SecretToken), "nothing is written")
}

// expectedEntries is the number of keyring entries a secret of this value takes: the manifest and its chunks.
func expectedEntries(value string) int {
	if len(value) <= chunkBytes && !strings.HasPrefix(value, chunkMarker) {
		return 1
	}
	return 1 + (len(value)+chunkBytes-1)/chunkBytes
}

func TestAManifestWriteThatLandsAfterTheBoundKeepsItsChunks(t *testing.T) {
	ctx := context.Background()
	memory := newMemKeyring()
	b := memory.backend()
	set := b.set
	release, landed := make(chan struct{}), make(chan struct{})
	b.set = func(service, u, password string) error {
		if strings.Contains(u, "#") {
			return set(service, u, password)
		}
		<-release
		defer close(landed)
		return set(service, u, password)
	}
	vault := newVault(b, 50*time.Millisecond)

	err := vault.Put(ctx, "a1", outbound.SecretToken, tenKiB())
	require.ErrorIs(t, err, cerrors.ErrKeyringUnavailable)
	close(release)
	<-landed

	got, err := vault.Get(ctx, "a1", outbound.SecretToken)
	require.NoError(t, err)
	assert.Equal(t, tenKiB(), got)
}
