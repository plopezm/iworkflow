package components

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
)

// The integrations toolset has a label in every language of the bots screen, and the labels of the other toolsets are kept.
func TestIntegrationsToolsetHasALabelInEveryLanguage(t *testing.T) {
	want := map[string]string{
		"en": "Integrations: read, and write after your approval",
		"es": "Integraciones: leer, y escribir tras tu aprobación",
		"zh": "Integrations: read, and write after your approval",
		"de": "Integrations: read, and write after your approval",
		"fr": "Integrations: read, and write after your approval",
	}
	for code, label := range want {
		ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang="+code))
		assert.Equal(t, label, toolsetText(ctx, "integrations"), code)
	}
	en := i18n.WithState(context.Background(), i18n.Detect("iw-lang=en"))
	assert.Equal(t, "Internet: search and fetch", toolsetText(en, "web"), "the label of an existing toolset is kept")
}
