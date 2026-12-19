package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

func TestNewBtwQuestion(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr error
	}{
		{name: "trims surrounding blanks", raw: "  ¿Por qué Elements?\n", want: "¿Por qué Elements?"},
		{name: "keeps inner newlines", raw: "a\nb", want: "a\nb"},
		{name: "rejects empty", raw: "", wantErr: werrors.ErrBtwQuestionEmpty},
		{name: "rejects blanks only", raw: " \n\t ", wantErr: werrors.ErrBtwQuestionEmpty},
		{name: "rejects too long", raw: strings.Repeat("x", models.MaxBtwQuestionRunes+1), wantErr: werrors.ErrBtwQuestionTooLong},
		{name: "accepts the limit", raw: strings.Repeat("x", models.MaxBtwQuestionRunes), want: strings.Repeat("x", models.MaxBtwQuestionRunes)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := models.NewBtwQuestion(tc.raw)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.String())
		})
	}
}

func TestBtwCapabilityIsDeclaredPerRuntimeNotInFull(t *testing.T) {
	// Pi, cursor and agy do not fork a session yet: the full set must not promise it.
	assert.False(t, models.FullAgentCapabilities().Btw)
	assert.False(t, models.MinimalAgentCapabilities().Btw)
}

func TestBtwEventKinds(t *testing.T) {
	assert.Equal(t, models.BtwEvent{Kind: models.BtwDelta, Text: "hola"}, models.NewBtwDelta("hola"))
	assert.Equal(t, models.BtwEvent{Kind: models.BtwDone, Tokens: 1200}, models.NewBtwDone(1200))
	assert.Equal(t, models.BtwEvent{Kind: models.BtwFailed, Text: "boom"}, models.NewBtwFailed("boom"))
	assert.True(t, models.NewBtwDone(0).Kind.Terminal())
	assert.True(t, models.NewBtwFailed("x").Kind.Terminal())
	assert.False(t, models.NewBtwDelta("x").Kind.Terminal())
}
