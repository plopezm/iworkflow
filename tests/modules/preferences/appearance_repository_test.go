package preferences_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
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

func TestAppearanceOverwriteReplacesTheWholeLook(t *testing.T) {
	ctx := context.Background()
	repository := persistence.NewPreferencesRepository(dbtest.New(t))
	require.NoError(t, repository.SaveAppearance(ctx, mustAppearance(t, models.AppearanceInput{Theme: "dark", Palette: "rose", Panel: 60, Bubbles: "classic", Glow: "off"})))

	require.NoError(t, repository.SaveAppearance(ctx, models.DefaultAppearance()))
	look, err := repository.Appearance(ctx)

	require.NoError(t, err)
	require.Equal(t, models.DefaultAppearance(), *look)
}

func TestDamagedAppearanceCountsAsUnset(t *testing.T) {
	for _, value := range []string{`not json`, `{"theme":"neon"}`, `[]`} {
		db := dbtest.New(t)
		insertRaw(t, db, "appearance", value)
		repository := persistence.NewPreferencesRepository(db)

		look, err := repository.Appearance(context.Background())

		require.NoError(t, err, value)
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
	require.Equal(t, 80, look.Panel())
	require.Equal(t, 0, look.Blur())
	require.Equal(t, 90, look.Window())
	require.Equal(t, models.BubblesRounded, look.Bubbles())
	require.Equal(t, models.GlowOn, look.Glow())
}
