package models_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

func TestProviderNeverPrintsItsSecretWithAnyVerb(t *testing.T) {
	const secret = "sk-fmt-SECRET-987"
	provider, err := models.NewProvider("p1", "Cloud", models.KindAnthropic, models.CredentialAPIKey, "", secret)
	require.NoError(t, err)

	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
		assert.NotContains(t, fmt.Sprintf(format, provider), secret, "verb %s", format)
		assert.NotContains(t, fmt.Sprintf(format, &provider), secret, "verb %s on a pointer", format)
	}
	assert.NotContains(t, fmt.Sprintf("%#v", []models.Provider{provider}), secret)
}

func TestProviderGoStringIsTheRedactedString(t *testing.T) {
	provider, err := models.NewProvider("p1", "Cloud", models.KindAnthropic, models.CredentialAPIKey, "", "sk-fmt-SECRET-987")
	require.NoError(t, err)

	assert.Equal(t, provider.String(), provider.GoString(), "the Go-syntax form is the redacted text too")
}
