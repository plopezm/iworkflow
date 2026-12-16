package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
	"iworkflow/internal/modules/summaries/domain/models"
)

// The instruction is sent only while the switch is on; a switch that cannot be read sends nothing.
func TestGetPromptInstructionFollowsTheSwitch(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		settings *fakeSettings
		want     string
	}{
		"on":         {settings: &fakeSettings{enabled: true}, want: models.PromptInstruction},
		"off":        {settings: &fakeSettings{enabled: false}, want: ""},
		"unreadable": {settings: &fakeSettings{err: errors.New("database is locked")}, want: ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := application.NewGetPromptInstruction(tc.settings).Execute(context.Background())

			assert.Equal(t, tc.want, got)
		})
	}
}

func TestGetCaptureSettingReportsTheSwitch(t *testing.T) {
	t.Parallel()
	enabled, err := application.NewGetCaptureSetting(&fakeSettings{enabled: true}).Execute(context.Background())
	require.NoError(t, err)
	assert.True(t, enabled)

	readFails := errors.New("database is locked")
	_, err = application.NewGetCaptureSetting(&fakeSettings{err: readFails}).Execute(context.Background())
	require.ErrorIs(t, err, readFails)
}

func TestSetCaptureSettingStoresTheSwitch(t *testing.T) {
	t.Parallel()
	settings := &fakeSettings{enabled: true}

	require.NoError(t, application.NewSetCaptureSetting(settings).Execute(context.Background(), false))

	assert.Equal(t, []bool{false}, settings.sets)
	enabled, err := application.NewGetCaptureSetting(settings).Execute(context.Background())
	require.NoError(t, err)
	assert.False(t, enabled)

	writeFails := errors.New("disk full")
	err = application.NewSetCaptureSetting(&fakeSettings{err: writeFails}).Execute(context.Background(), true)
	require.ErrorIs(t, err, writeFails)
}
