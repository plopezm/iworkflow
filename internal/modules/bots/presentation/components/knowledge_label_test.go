package components

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
)

// The knowledge toolset has a label in every language of the bots screen.
func TestKnowledgeToolsetHasALabelInEveryLanguage(t *testing.T) {
	want := map[string]string{
		"en": "Knowledge: add text and web pages as sources, list and remove them",
		"es": "Conocimiento: añadir textos y páginas web como fuentes, listarlas y eliminarlas",
		"zh": "Knowledge: add text and web pages as sources, list and remove them",
		"de": "Knowledge: add text and web pages as sources, list and remove them",
		"fr": "Knowledge: add text and web pages as sources, list and remove them",
	}
	for code, label := range want {
		ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang="+code))
		assert.Equal(t, label, toolsetText(ctx, "knowledge"), code)
	}
}
