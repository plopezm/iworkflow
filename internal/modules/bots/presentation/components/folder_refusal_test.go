package components

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
)

// The refusals of a bot's folder are said in the language of the screen, never in English outside English.
func TestFolderRefusalIsTranslatedInEveryLanguage(t *testing.T) {
	cases := map[string]struct {
		reason string
		path   string
		es     string
	}{
		"unknown":    {reason: "unknown_data", es: "no se conoce la carpeta de datos"},
		"inside":     {reason: "inside_data", path: "/x", es: "el directorio del bot /x está dentro de la carpeta de datos de la app"},
		"contains":   {reason: "contains_data", path: "/x", es: "el directorio del bot /x contiene la carpeta de datos de la app"},
		"unresolved": {reason: "unresolved", path: "/x", es: "no se puede resolver el directorio del bot /x"},
	}
	for name, tc := range cases {
		for _, code := range []string{"en", "es", "zh", "de", "fr"} {
			ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang="+code))
			got := FolderRefusalWords(ctx, tc.reason, tc.path)
			require.NotEmpty(t, got, "%s in %s", name, code)
			if code == "es" {
				assert.Equal(t, tc.es, got, "%s in es", name)
			}
			if code != "en" {
				assert.NotEqual(t, FolderRefusalWords(i18n.WithState(context.Background(), i18n.Detect("iw-lang=en")), tc.reason, tc.path), got, "%s in %s is not English", name, code)
			}
		}
	}
}

// The model messages of the form are in the language of the screen, in every language.
func TestModelMessagesAreTranslatedInEveryLanguage(t *testing.T) {
	messages := map[string]i18n.Msg{
		"choose provider first": msgChooseProviderFirst,
		"choose model":          msgChooseModel,
		"models loading":        msgModelsLoading,
		"models failed":         msgModelsFailed,
		"model not listed":      msgModelNotListed,
		"no models listed":      msgNoModelsListed,
	}
	for name, msg := range messages {
		for _, code := range []string{"zh", "de", "fr"} {
			ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang="+code))
			assert.NotEqual(t, msg.En, msg.T(ctx), "%s in %s", name, code)
		}
	}
}
