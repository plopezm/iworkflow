// Package keyring implements the secret vault on the operating system keyring (Secret Service on Linux, Keychain on
// macOS, Credential Manager on Windows) through github.com/zalando/go-keyring. Without a keyring nothing is stored: the
// operations fail with errors.ErrKeyringUnavailable.
//
// A keyring entry has a size limit (2560 bytes on Windows), so a secret larger than chunkBytes is split. The entry of the
// secret then holds a manifest (chunkMarker and a JSON description), and the parts live in entries of their own, named after
// the secret and a random nonce of that write. An overwrite writes the new parts and the new manifest first and removes the
// parts of the previous value last, so a failed write leaves the previous secret whole.
package keyring

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	zkeyring "github.com/zalando/go-keyring"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

const (
	// service is the keyring service name of every entry of the feature.
	service = "iworkflow-cloud-accounts"
	// defaultTimeout bounds one keyring call. A dbus that never answers must not block a request forever.
	defaultTimeout = 10 * time.Second
	// chunkBytes is the most secret bytes one keyring entry holds. Windows Credential Manager refuses a blob over 2560 bytes
	// and the macOS command line caps an entry near 4 KiB once base64 encoded, so larger secrets are split.
	chunkBytes = 1024
	// chunkMarker starts the manifest that stands in for a split secret. A value that starts with it is always a manifest,
	// so a plain value that happens to start with it is stored as a one-chunk manifest too. It is printable: a D-Bus string
	// cannot carry a NUL byte.
	chunkMarker = "iwf-chunks/v1:"
	// maxSecretBytes caps one secret, so a split secret is a handful of entries.
	maxSecretBytes = 64 << 10
	// nonceBytes is the random part that names the entries of one write.
	nonceBytes = 8
)

// allKinds lists the secret kinds an account can hold, so DeleteAccount removes each of them.
var allKinds = []outbound.SecretKind{outbound.SecretClientSecret, outbound.SecretToken, outbound.SecretPassword}

// backend is the keyring API. Tests replace it to simulate a hanging or failing keyring.
type backend struct {
	set func(service, user, password string) error
	get func(service, user string) (string, error)
	del func(service, user string) error
}

func systemBackend() backend {
	return backend{set: zkeyring.Set, get: zkeyring.Get, del: zkeyring.Delete}
}

// Vault stores the secrets of the cloud accounts in the system keyring.
type Vault struct {
	backend backend
	timeout time.Duration
}

var _ outbound.SecretVault = (*Vault)(nil)

// NewVault returns the vault on the system keyring.
func NewVault() *Vault {
	return newVault(systemBackend(), defaultTimeout)
}

func newVault(b backend, timeout time.Duration) *Vault {
	return &Vault{backend: b, timeout: timeout}
}

// manifest describes a split secret: the nonce that names its parts, how many there are, and the size and SHA-256 of the
// whole value, so a part that was replaced or lost is detected instead of returned.
type manifest struct {
	Nonce  string `json:"nonce"`
	Size   int    `json:"size"`
	Chunks int    `json:"chunks"`
	Sum    string `json:"sha256"`
}

// Put stores one secret, replacing the previous value. The value must not be empty and at most maxSecretBytes long.
func (v *Vault) Put(ctx context.Context, accountID string, kind outbound.SecretKind, value string) error {
	if value == "" {
		return fmt.Errorf("%w: the secret is empty", cerrors.ErrInvalidAccount)
	}
	if len(value) > maxSecretBytes {
		return fmt.Errorf("%w: the secret is larger than %d bytes", cerrors.ErrInvalidAccount, maxSecretBytes)
	}
	previous, err := v.readUser(ctx, user(accountID, kind))
	if err != nil && !errors.Is(err, cerrors.ErrSecretNotFound) {
		return err
	}

	stored, fresh, err := v.storeParts(ctx, accountID, kind, value)
	if err != nil {
		return err
	}
	if err := v.setUser(ctx, user(accountID, kind), stored); err != nil {
		// A write that was abandoned may still land, so its parts must stay for the manifest to point at.
		if errors.Is(err, errOutcomeUnknown) {
			return err
		}
		if cleanup := v.removeEntries(ctx, fresh); cleanup != nil {
			err = errors.Join(err, cleanup)
		}
		return err
	}

	// The new value is in place. The parts of the previous one are stale now and go. A damaged previous manifest names no
	// parts, so there is nothing to remove for it.
	old, split, parseErr := parseManifest(previous)
	if parseErr == nil && split {
		if err := v.removeEntries(ctx, chunkUsers(accountID, kind, old)); err != nil {
			return fmt.Errorf("remove the previous parts of the secret: %w", err)
		}
	}
	return nil
}

// storeParts writes the parts of a value that needs them and returns what the secret entry must hold: the value itself,
// or the manifest of its parts, plus the entries it wrote.
func (v *Vault) storeParts(ctx context.Context, accountID string, kind outbound.SecretKind, value string) (string, []string, error) {
	if !needsManifest(value) {
		return value, nil, nil
	}
	m, users, err := v.writeChunks(ctx, accountID, kind, value)
	if err != nil {
		return "", nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		err = fmt.Errorf("%w: encode the manifest", cerrors.ErrInvalidAccount)
		if cleanup := v.removeEntries(ctx, users); cleanup != nil {
			err = errors.Join(err, cleanup)
		}
		return "", nil, err
	}
	return chunkMarker + string(raw), users, nil
}

// writeChunks writes every part of a value. A part that cannot be written removes the parts already written.
func (v *Vault) writeChunks(ctx context.Context, accountID string, kind outbound.SecretKind, value string) (manifest, []string, error) {
	nonce, err := newNonce()
	if err != nil {
		return manifest{}, nil, err
	}
	sum := sha256.Sum256([]byte(value))
	m := manifest{Nonce: nonce, Size: len(value), Chunks: chunkCount(len(value)), Sum: hex.EncodeToString(sum[:])}
	users := chunkUsers(accountID, kind, m)
	for i, u := range users {
		if err := v.setUser(ctx, u, value[i*chunkBytes:min((i+1)*chunkBytes, len(value))]); err != nil {
			if cleanup := v.removeEntries(ctx, users[:i]); cleanup != nil {
				err = errors.Join(err, cleanup)
			}
			return manifest{}, nil, err
		}
	}
	return m, users, nil
}

// Get returns one secret, or errors.ErrSecretNotFound when the keyring has no entry for it. A split secret whose parts are
// missing or changed is reported as not found too: it is never returned partly.
func (v *Vault) Get(ctx context.Context, accountID string, kind outbound.SecretKind) (string, error) {
	raw, err := v.readUser(ctx, user(accountID, kind))
	if err != nil {
		return "", err
	}
	m, split, err := parseManifest(raw)
	if err != nil {
		return "", errDamaged
	}
	if !split {
		return raw, nil
	}
	return v.readChunks(ctx, accountID, kind, m)
}

// readChunks joins the parts of a split secret and checks them against the manifest.
func (v *Vault) readChunks(ctx context.Context, accountID string, kind outbound.SecretKind, m manifest) (string, error) {
	var b strings.Builder
	b.Grow(m.Size)
	for _, u := range chunkUsers(accountID, kind, m) {
		part, err := v.readUser(ctx, u)
		if errors.Is(err, cerrors.ErrSecretNotFound) {
			return "", errDamaged
		}
		if err != nil {
			return "", err
		}
		b.WriteString(part)
	}
	value := b.String()
	sum := sha256.Sum256([]byte(value))
	if len(value) != m.Size || hex.EncodeToString(sum[:]) != m.Sum {
		return "", errDamaged
	}
	return value, nil
}

// errOutcomeUnknown marks a call that was abandoned while running: the platform may still apply it.
var errOutcomeUnknown = errors.New("the outcome of the keyring call is unknown")

// errDamaged is returned for a split secret whose parts are missing or do not match the manifest. It wraps not-found, so
// the caller asks the user to connect again instead of using a partial secret.
var errDamaged = fmt.Errorf("%w: the stored secret is incomplete or damaged", cerrors.ErrSecretNotFound)

// DeleteAccount removes every secret of the account, with the parts of a split one. Entries that do not exist are not an
// error. A part that cannot be removed keeps the manifest, so the removal can be retried.
func (v *Vault) DeleteAccount(ctx context.Context, accountID string) error {
	var first error
	for _, kind := range allKinds {
		if err := v.deleteSecret(ctx, accountID, kind); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (v *Vault) deleteSecret(ctx context.Context, accountID string, kind outbound.SecretKind) error {
	raw, err := v.readUser(ctx, user(accountID, kind))
	if errors.Is(err, cerrors.ErrSecretNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if m, split, parseErr := parseManifest(raw); parseErr == nil && split {
		if err := v.removeEntries(ctx, chunkUsers(accountID, kind, m)); err != nil {
			return err
		}
	}
	if err := v.delUser(ctx, user(accountID, kind)); err != nil && !errors.Is(err, cerrors.ErrSecretNotFound) {
		return err
	}
	return nil
}

// removeEntries deletes keyring entries, tolerating the ones that do not exist, and reports every other failure.
func (v *Vault) removeEntries(ctx context.Context, users []string) error {
	var errs []error
	for _, u := range users {
		if err := v.delUser(ctx, u); err != nil && !errors.Is(err, cerrors.ErrSecretNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (v *Vault) readUser(ctx context.Context, u string) (string, error) {
	return v.call(ctx, func() (string, error) {
		return v.backend.get(service, u)
	})
}

func (v *Vault) setUser(ctx context.Context, u string, value string) error {
	_, err := v.call(ctx, func() (string, error) {
		return "", v.backend.set(service, u, value)
	})
	return err
}

func (v *Vault) delUser(ctx context.Context, u string) error {
	_, err := v.call(ctx, func() (string, error) {
		return "", v.backend.del(service, u)
	})
	return err
}

// call runs one keyring operation with a bound. The library call cannot be cancelled, so when the bound expires the
// goroutine that waits for it stays until the platform answers, and the caller gets an error at once.
func (v *Vault) call(ctx context.Context, op func() (string, error)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("keyring call not started: %w", err)
	}
	type outcome struct {
		value string
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		value, err := op()
		done <- outcome{value: value, err: err}
	}()
	timer := time.NewTimer(v.timeout)
	defer timer.Stop()
	select {
	case result := <-done:
		return result.value, classify(result.err)
	case <-timer.C:
		return "", fmt.Errorf("%w: the keyring did not answer in %s: %w", cerrors.ErrKeyringUnavailable, v.timeout, errOutcomeUnknown)
	case <-ctx.Done():
		return "", fmt.Errorf("keyring call cancelled: %w: %w", ctx.Err(), errOutcomeUnknown)
	}
}

// classify maps the library errors to domain errors. A keyring error text is kept as the cause, never a secret value.
func classify(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, zkeyring.ErrNotFound):
		return cerrors.ErrSecretNotFound
	default:
		return fmt.Errorf("%w: %w", cerrors.ErrKeyringUnavailable, err)
	}
}

// needsManifest says whether a value is stored as a manifest: when it is too large for one entry, or when it starts with the
// marker, so that a manifest is never mistaken for a plain value.
func needsManifest(value string) bool {
	return len(value) > chunkBytes || strings.HasPrefix(value, chunkMarker)
}

// parseManifest reads the manifest of an entry. split is false for a plain value; an entry that starts with the marker but
// does not hold a valid manifest is an error.
func parseManifest(raw string) (manifest, bool, error) {
	if !strings.HasPrefix(raw, chunkMarker) {
		return manifest{}, false, nil
	}
	var m manifest
	if err := json.Unmarshal([]byte(raw[len(chunkMarker):]), &m); err != nil {
		return manifest{}, true, fmt.Errorf("read the manifest: %w", err)
	}
	if len(m.Nonce) != nonceBytes*2 || m.Size <= 0 || m.Size > maxSecretBytes || m.Chunks != chunkCount(m.Size) || len(m.Sum) != sha256.Size*2 {
		return manifest{}, true, errors.New("the manifest is invalid")
	}
	return m, true, nil
}

// chunkCount is how many parts a value of that size takes.
func chunkCount(size int) int {
	return (size + chunkBytes - 1) / chunkBytes
}

// chunkUsers names the keyring entries of the parts of a split secret, in order.
func chunkUsers(accountID string, kind outbound.SecretKind, m manifest) []string {
	users := make([]string, 0, m.Chunks)
	for i := range m.Chunks {
		users = append(users, user(accountID, kind)+"#"+m.Nonce+"/"+strconv.Itoa(i))
	}
	return users
}

func newNonce() (string, error) {
	buf := make([]byte, nonceBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate a nonce: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func user(accountID string, kind outbound.SecretKind) string {
	return accountID + "/" + string(kind)
}
