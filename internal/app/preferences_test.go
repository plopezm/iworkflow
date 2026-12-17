package app_test

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/app"
	"iworkflow/internal/core/db/dbtest"
)

func setPreference(t *testing.T, db *sql.DB, key string, value string) {
	t.Helper()
	_, err := db.ExecContext(context.Background(),
		"INSERT INTO app_preferences (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	require.NoError(t, err)
}

func loadWithLog(t *testing.T, db *sql.DB) (app.Preferences, string) {
	t.Helper()
	var logs bytes.Buffer
	prefs, err := app.LoadPreferences(context.Background(), db, slog.New(slog.NewTextHandler(&logs, nil)))
	require.NoError(t, err)
	return prefs, logs.String()
}

func TestLoadPreferencesFallsBackToEveryInterfaceWhenTheSavedAddressIsNotOnThisComputer(t *testing.T) {
	db := dbtest.New(t)
	setPreference(t, db, "network_access", "true")
	setPreference(t, db, "listen_address", "203.0.113.9") // TEST-NET-3: never a local address

	prefs, logs := loadWithLog(t, db)

	require.True(t, prefs.NetworkAccess)
	require.False(t, prefs.SavedAddress.IsValid(), "the zero value means every interface")
	require.Contains(t, logs, "not on this computer")
}

func TestLoadPreferencesWarnsAndListensOnEveryInterfaceWhenTheSavedAddressIsDamaged(t *testing.T) {
	db := dbtest.New(t)
	setPreference(t, db, "network_access", "true")
	setPreference(t, db, "listen_address", "not-an-ip")

	prefs, logs := loadWithLog(t, db)

	require.True(t, prefs.NetworkAccess)
	require.False(t, prefs.SavedAddress.IsValid())
	require.Contains(t, logs, "damaged")
}

func TestLoadPreferencesLeavesTheAddressUnsetWhenNoneWasSaved(t *testing.T) {
	prefs, logs := loadWithLog(t, dbtest.New(t))

	require.False(t, prefs.SavedAddress.IsValid())
	require.NotContains(t, logs, "listen address")
}
