package preferences_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/outbound/persistence"
)

func mustAppearance(t *testing.T, input models.AppearanceInput) models.Appearance {
	t.Helper()
	look, err := models.NewAppearance(input)
	require.NoError(t, err)
	return look
}

func TestAppearanceIsNilBeforeAnySave(t *testing.T) {
	repository := persistence.NewPreferencesRepository(dbtest.New(t))

	look, err := repository.Appearance(context.Background())

	require.NoError(t, err)
	require.Nil(t, look)
}

func TestAppearanceSaveReadRoundtripKeepsEverySetting(t *testing.T) {
	ctx := context.Background()
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	saved := mustAppearance(t, models.AppearanceInput{Theme: "dark", Palette: "sunset", Panel: 35, Blur: 6, Window: 80, Bubbles: "classic", Glow: "off"})

	require.NoError(t, repository.SaveAppearance(ctx, saved))
	look, err := repository.Appearance(ctx)

	require.NoError(t, err)
	require.NotNil(t, look)
	require.Equal(t, saved, *look)
}

// The stored row is the marshaled input. If a field is added to the look and not to the input, or the input is not
// stored whole, the round trip above stops matching; this check names the missing key directly.
func TestEveryFieldOfTheLookIsStoredInTheRow(t *testing.T) {
	ctx := context.Background()
	db := dbtest.New(t)
	repository := persistence.NewPreferencesRepository(db)
	saved := mustAppearance(t, models.AppearanceInput{Theme: "light", Palette: "rose", Panel: 11, Blur: 12, Window: 13, Bubbles: "classic", Glow: "off"})
	require.NoError(t, repository.SaveAppearance(ctx, saved))

	var raw string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT value FROM app_preferences WHERE key = 'appearance'").Scan(&raw))
	var row map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &row))

	fields := reflect.TypeFor[models.AppearanceInput]()
	require.Len(t, row, fields.NumField(), "every input field is stored")
	for i := range fields.NumField() {
		name := fields.Field(i).Tag.Get("json")
		require.Contains(t, row, name)
	}
}

func TestAppearanceOverwriteReplacesTheWholeLook(t *testing.T) {
	ctx := context.Background()
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	require.NoError(t, repository.SaveAppearance(ctx, mustAppearance(t, models.AppearanceInput{Theme: "dark", Palette: "rose", Panel: 60, Bubbles: "classic", Glow: "off"})))

	require.NoError(t, repository.SaveAppearance(ctx, models.DefaultAppearance()))
	look, err := repository.Appearance(ctx)

	require.NoError(t, err)
	require.Equal(t, models.DefaultAppearance(), *look)
}

// A damaged row is observable: it comes back as ErrCorruptAppearance with no look, never as a silent nil.
func TestDamagedAppearanceIsReportedAsCorrupt(t *testing.T) {
	for _, value := range []string{`not json`, `{"theme":"neon"}`, `[]`, `null`} {
		db := dbtest.New(t)
		insertRaw(t, db, "appearance", value)
		repository := persistence.NewPreferencesRepository(db)

		look, err := repository.Appearance(context.Background())

		require.ErrorIs(t, err, domainerrors.ErrCorruptAppearance, value)
		require.Nil(t, look, value)
	}
}

func TestStoredOutOfRangeValuesAreClampedOnRead(t *testing.T) {
	db := dbtest.New(t)
	insertRaw(t, db, "appearance", `{"theme":"light","palette":"neon","panel":500,"blur":-4,"window":99,"bubbles":"square","glow":"maybe"}`)
	repository := persistence.NewPreferencesRepository(db)

	look, err := repository.Appearance(context.Background())

	require.NoError(t, err)
	require.NotNil(t, look)
	require.Equal(t, models.ThemeLight, look.Theme())
	require.Equal(t, models.PaletteDefault, look.Palette())
	require.Equal(t, models.PanelBounds().Max, look.Panel())
	require.Equal(t, models.BlurBounds().Min, look.Blur())
	require.Equal(t, models.WindowBounds().Max, look.Window())
	require.Equal(t, models.BubblesRounded, look.Bubbles())
	require.Equal(t, models.GlowOn, look.Glow())
}
