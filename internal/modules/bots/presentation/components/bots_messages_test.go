package components

import (
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

// The "no embeddings" option is the first one of the embeddings select, and the phone select clips a long label: it names the choice
// in a few words in every language.
func TestNoEmbeddingsLabelFitsThePhoneSelect(t *testing.T) {
	const maxRunes = 24
	for code, label := range map[string]string{
		"en": msgNoEmbeddings.En, "es": msgNoEmbeddings.Es, "zh": msgNoEmbeddings.Zh, "de": msgNoEmbeddings.De, "fr": msgNoEmbeddings.Fr,
	} {
		assert.LessOrEqual(t, utf8.RuneCountInString(label), maxRunes, "%s: %q is too long for the 390 px select", code, label)
	}
	assert.Equal(t, "Ninguno (solo palabras)", msgNoEmbeddings.Es)
}
