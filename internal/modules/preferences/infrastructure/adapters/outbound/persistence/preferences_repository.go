// Package persistence implements the preferences repository port on top of SQLite (sqlc).
package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/domain/ports/outbound"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/outbound/persistence/sqlcgen"
)

// Keys of the app_preferences table.
const (
	languageKey      = "language"
	networkAccessKey = "network_access"
	listenPortKey    = "listen_port"
	listenAddressKey = "listen_address"
	requireTokenKey  = "require_access_token"
	accessTokenKey   = "access_token"
	terminalShellKey = "terminal_shell"
	agentModeKey     = "default_agent_mode"
	appearanceKey    = "appearance"
)

// Stored booleans. Anything other than the explicit value counts as the default.
const (
	enabledValue  = "true"
	disabledValue = "false"
)

// PreferencesRepository stores each preference as one row of app_preferences.
type PreferencesRepository struct {
	queries *sqlcgen.Queries
}

var _ outbound.PreferencesRepository = (*PreferencesRepository)(nil)

// NewPreferencesRepository builds the repository on an open database handle.
func NewPreferencesRepository(db *sql.DB) *PreferencesRepository {
	return &PreferencesRepository{queries: sqlcgen.New(db)}
}

// Language returns the stored language; a value this build does not know counts as unset.
func (r *PreferencesRepository) Language(ctx context.Context) (*models.UILanguage, error) {
	value, found, err := r.lookup(ctx, languageKey)
	if err != nil || !found {
		return nil, err
	}
	language, parseErr := models.ParseUILanguage(value)
	if parseErr != nil {
		// Written by a newer version: behave as if nothing was chosen.
		return nil, nil
	}
	return &language, nil
}

// SaveLanguage stores the language code.
func (r *PreferencesRepository) SaveLanguage(ctx context.Context, language models.UILanguage) error {
	return r.store(ctx, languageKey, language.Code())
}

// NetworkAccess reports true only for an explicit opt-in; anything else keeps the server private.
func (r *PreferencesRepository) NetworkAccess(ctx context.Context) (bool, error) {
	value, found, err := r.lookup(ctx, networkAccessKey)
	if err != nil {
		return false, err
	}
	return found && value == enabledValue, nil
}

// SaveNetworkAccess stores the flag as "true" or "false".
func (r *PreferencesRepository) SaveNetworkAccess(ctx context.Context, enabled bool) error {
	return r.store(ctx, networkAccessKey, flagValue(enabled))
}

// ListenPort returns the stored port; a damaged value counts as unset so the default port applies.
func (r *PreferencesRepository) ListenPort(ctx context.Context) (*models.ListenPort, error) {
	value, found, err := r.lookup(ctx, listenPortKey)
	if err != nil || !found {
		return nil, err
	}
	port, parseErr := models.ParseListenPort(value)
	if parseErr != nil {
		return nil, nil
	}
	return &port, nil
}

// SaveListenPort stores the port number.
func (r *PreferencesRepository) SaveListenPort(ctx context.Context, port models.ListenPort) error {
	return r.store(ctx, listenPortKey, strconv.FormatUint(uint64(port.Port()), 10))
}

// ListenAddress returns the stored address; a missing value counts as every interface. A damaged value also yields
// every interface, but with an error wrapping domainerrors.ErrCorruptListenAddress so the caller can log it.
func (r *PreferencesRepository) ListenAddress(ctx context.Context) (models.ListenAddress, error) {
	value, found, err := r.lookup(ctx, listenAddressKey)
	if err != nil || !found {
		return models.AllInterfacesAddress(), err
	}
	address, parseErr := models.ParseListenAddress(value)
	if parseErr != nil {
		return models.AllInterfacesAddress(), fmt.Errorf("%w: %w", domainerrors.ErrCorruptListenAddress, parseErr)
	}
	return address, nil
}

// SaveListenAddress stores the address in dotted form.
func (r *PreferencesRepository) SaveListenAddress(ctx context.Context, address models.ListenAddress) error {
	return r.store(ctx, listenAddressKey, address.String())
}

// TerminalShell returns the stored shell; a damaged value counts as unset so the default applies.
func (r *PreferencesRepository) TerminalShell(ctx context.Context) (models.TerminalShell, error) {
	value, found, err := r.lookup(ctx, terminalShellKey)
	if err != nil || !found {
		return models.TerminalShell{}, err
	}
	shell, parseErr := models.ParseTerminalShell(value)
	if parseErr != nil {
		return models.TerminalShell{}, nil
	}
	return shell, nil
}

// SaveTerminalShell stores the shell path; the zero value stores an empty path, which means the default.
func (r *PreferencesRepository) SaveTerminalShell(ctx context.Context, shell models.TerminalShell) error {
	return r.store(ctx, terminalShellKey, shell.Path())
}

// DefaultAgentMode returns the stored mode; a missing or damaged value counts as chat.
func (r *PreferencesRepository) DefaultAgentMode(ctx context.Context) (models.DefaultAgentMode, error) {
	value, found, err := r.lookup(ctx, agentModeKey)
	if err != nil || !found {
		return models.DefaultAgentModeChat, err
	}
	mode, parseErr := models.ParseDefaultAgentMode(value)
	if parseErr != nil {
		return models.DefaultAgentModeChat, nil
	}
	return mode, nil
}

// DefaultAgentModeChosen reports whether a row exists for the mode. The row is written only by a choice, so
// a damaged value still means the user was asked.
func (r *PreferencesRepository) DefaultAgentModeChosen(ctx context.Context) (bool, error) {
	_, found, err := r.lookup(ctx, agentModeKey)
	if err != nil {
		return false, err
	}
	return found, nil
}

// SaveDefaultAgentMode stores the wire value of the mode.
func (r *PreferencesRepository) SaveDefaultAgentMode(ctx context.Context, mode models.DefaultAgentMode) error {
	return r.store(ctx, agentModeKey, mode.String())
}

// ChooseDefaultAgentMode inserts the mode unless a row exists. The insert is one statement, so concurrent
// first answers cannot overwrite each other.
func (r *PreferencesRepository) ChooseDefaultAgentMode(ctx context.Context, mode models.DefaultAgentMode) (bool, error) {
	rows, err := r.queries.InsertPreferenceIfAbsent(ctx, sqlcgen.InsertPreferenceIfAbsentParams{Key: agentModeKey, Value: mode.String()})
	if err != nil {
		return false, &domainerrors.RepositoryError{Cause: err}
	}
	return rows > 0, nil
}

// RequireAccessToken drops the requirement only on an explicit opt-out; missing or unknown values
// keep the token required.
func (r *PreferencesRepository) RequireAccessToken(ctx context.Context) (bool, error) {
	value, found, err := r.lookup(ctx, requireTokenKey)
	if err != nil {
		return false, err
	}
	return !found || value != disabledValue, nil
}

// SaveRequireAccessToken stores the flag as "true" or "false".
func (r *PreferencesRepository) SaveRequireAccessToken(ctx context.Context, required bool) error {
	return r.store(ctx, requireTokenKey, flagValue(required))
}

// AccessToken returns the stored token; a damaged value counts as missing so a fresh one is made.
func (r *PreferencesRepository) AccessToken(ctx context.Context) (*models.AccessToken, error) {
	value, found, err := r.lookup(ctx, accessTokenKey)
	if err != nil || !found {
		return nil, err
	}
	token, parseErr := models.ParseAccessToken(value)
	if parseErr != nil {
		return nil, nil
	}
	return &token, nil
}

// SaveAccessToken stores the token value.
func (r *PreferencesRepository) SaveAccessToken(ctx context.Context, token models.AccessToken) error {
	return r.store(ctx, accessTokenKey, token.Value())
}

// Appearance returns the saved look, or nil when none is saved. A row this build cannot decode or validate is
// reported as domainerrors.ErrCorruptAppearance with no look, so the caller falls back to the defaults and can
// tell the damage apart from an empty row.
func (r *PreferencesRepository) Appearance(ctx context.Context) (*models.Appearance, error) {
	value, found, err := r.lookup(ctx, appearanceKey)
	if err != nil || !found {
		return nil, err
	}
	var input models.AppearanceInput
	if decodeErr := json.Unmarshal([]byte(value), &input); decodeErr != nil {
		return nil, fmt.Errorf("%w: %w", domainerrors.ErrCorruptAppearance, decodeErr)
	}
	look, parseErr := models.NewAppearance(input)
	if parseErr != nil {
		return nil, fmt.Errorf("%w: %w", domainerrors.ErrCorruptAppearance, parseErr)
	}
	return &look, nil
}

// SaveAppearance stores the whole look as one JSON row. The row is the marshaled models.AppearanceInput, so a field
// added to the look is stored without a second list to keep in step.
func (r *PreferencesRepository) SaveAppearance(ctx context.Context, look models.Appearance) error {
	data, err := json.Marshal(look.Input())
	if err != nil {
		return &domainerrors.RepositoryError{Cause: err}
	}
	return r.store(ctx, appearanceKey, string(data))
}

// lookup reads one preference; found is false when the row does not exist.
func (r *PreferencesRepository) lookup(ctx context.Context, key string) (string, bool, error) {
	row, err := r.queries.GetPreference(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, &domainerrors.RepositoryError{Cause: err}
	}
	return row.Value, true, nil
}

// store upserts one preference row.
func (r *PreferencesRepository) store(ctx context.Context, key string, value string) error {
	err := r.queries.UpsertPreference(ctx, sqlcgen.UpsertPreferenceParams{Key: key, Value: value})
	if err != nil {
		return &domainerrors.RepositoryError{Cause: err}
	}
	return nil
}

func flagValue(enabled bool) string {
	if enabled {
		return enabledValue
	}
	return disabledValue
}
