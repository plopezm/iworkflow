// Package outbound holds the ports the preferences use cases need from infrastructure.
package outbound

import (
	"context"

	"iworkflow/internal/modules/preferences/domain/models"
)

// PreferencesRepository stores the preferences. Optional values are returned as nil until they
// are set; a stored value this build cannot read is also reported as nil.
type PreferencesRepository interface {
	// Language returns the interface language the user picked.
	Language(ctx context.Context) (*models.UILanguage, error)
	SaveLanguage(ctx context.Context, language models.UILanguage) error
	// NetworkAccess reports whether the server listens on every network interface (false until enabled).
	NetworkAccess(ctx context.Context) (bool, error)
	SaveNetworkAccess(ctx context.Context, enabled bool) error
	// ListenPort returns the port chosen by the user.
	ListenPort(ctx context.Context) (*models.ListenPort, error)
	SaveListenPort(ctx context.Context, port models.ListenPort) error
	// ListenAddress returns the address the server binds to while network access is on; every interface until set.
	// A stored value this build cannot read returns every interface with an error wrapping
	// domainerrors.ErrCorruptListenAddress.
	ListenAddress(ctx context.Context) (models.ListenAddress, error)
	SaveListenAddress(ctx context.Context, address models.ListenAddress) error
	// TerminalShell returns the shell chosen for the terminals; the zero value means the platform default.
	TerminalShell(ctx context.Context) (models.TerminalShell, error)
	SaveTerminalShell(ctx context.Context, shell models.TerminalShell) error
	// DefaultAgentMode returns the mode the agents screen starts in; chat until a choice is stored.
	DefaultAgentMode(ctx context.Context) (models.DefaultAgentMode, error)
	SaveDefaultAgentMode(ctx context.Context, mode models.DefaultAgentMode) error
	// ChooseDefaultAgentMode stores the mode only when none is stored yet, in one step, and reports whether it
	// did. It never overwrites an earlier choice.
	ChooseDefaultAgentMode(ctx context.Context, mode models.DefaultAgentMode) (bool, error)
	// DefaultAgentModeChosen reports whether a mode was ever stored; a damaged stored value still counts.
	DefaultAgentModeChosen(ctx context.Context) (bool, error)
	// RequireAccessToken reports whether network access demands the token (true unless switched off).
	RequireAccessToken(ctx context.Context) (bool, error)
	SaveRequireAccessToken(ctx context.Context, required bool) error
	// AccessToken returns the stored token, if one has been generated.
	AccessToken(ctx context.Context) (*models.AccessToken, error)
	SaveAccessToken(ctx context.Context, token models.AccessToken) error
	// Appearance returns the saved look of the interface: nil and no error until one is saved. A stored value this
	// build cannot read returns nil with an error wrapping domainerrors.ErrCorruptAppearance.
	Appearance(ctx context.Context) (*models.Appearance, error)
	// SaveAppearance stores the whole look in one step, so the browser always reads a complete set.
	SaveAppearance(ctx context.Context, appearance models.Appearance) error
}
