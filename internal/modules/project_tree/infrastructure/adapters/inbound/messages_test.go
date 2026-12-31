package inbound

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
)

// The refusal of a change on a remote task is shown in every supported language, and no two languages share a text.
func TestRemoteReadOnlyRefusalIsTranslatedInEveryLanguage(t *testing.T) {
	seen := map[string]i18n.Locale{}
	for _, locale := range i18n.All {
		ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})

		text := userMessage(ctx, treeerrors.RemoteReadOnly())

		require.NotEmpty(t, text, string(locale))
		if other, dup := seen[text]; dup {
			t.Fatalf("%s and %s share the refusal text %q", other, locale, text)
		}
		seen[text] = locale
	}
}

// The request language picks the text: German users read German.
func TestRemoteReadOnlyRefusalFollowsTheRequestLanguage(t *testing.T) {
	german := i18n.State{Locale: i18n.De, Chosen: true}

	text := userMessage(i18n.WithState(context.Background(), german), treeerrors.RemoteReadOnly())

	assert.Equal(t, msgRemoteReadOnly.In(i18n.De), text)
	assert.Contains(t, text, "irelay")
}

// Every other error keeps its text, whatever the language, so the Spanish texts of the Rust version stay as they are.
func TestOtherErrorsKeepTheirText(t *testing.T) {
	err := treeerrors.PathNotFound("x.txt")

	text := userMessage(i18n.WithState(context.Background(), i18n.State{Locale: i18n.De, Chosen: true}), err)

	assert.Equal(t, err.Error(), text)
}

// A cut change list of a remote task is refused in every supported language, with a text of its own in each.
func TestRemoteChangesTruncatedIsTranslatedInEveryLanguage(t *testing.T) {
	seen := map[string]i18n.Locale{}
	for _, locale := range i18n.All {
		ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})

		text := userMessage(ctx, treeerrors.RemoteChangesTruncated())

		require.NotEmpty(t, text, string(locale))
		if other, dup := seen[text]; dup {
			t.Fatalf("%s and %s share the truncated-list text %q", other, locale, text)
		}
		seen[text] = locale
	}
}

// The request language picks the truncated-list text, and the Spanish one is not the fallback of the others.
func TestRemoteChangesTruncatedFollowsTheRequestLanguage(t *testing.T) {
	french := i18n.State{Locale: i18n.Fr, Chosen: true}

	text := userMessage(i18n.WithState(context.Background(), french), treeerrors.RemoteChangesTruncated())

	assert.Equal(t, msgRemoteChangesTruncated.In(i18n.Fr), text)
	assert.NotEqual(t, msgRemoteChangesTruncated.In(i18n.Es), text)
}

// A node that predates the write and symbol routes is named in every supported language, with a text of its own in each,
// so the user knows to update the node rather than retry.
func TestNodeNeedsUpdateIsTranslatedInEveryLanguage(t *testing.T) {
	seen := map[string]i18n.Locale{}
	for _, locale := range i18n.All {
		ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})

		text := userMessage(ctx, treeerrors.NodeNeedsUpdate())

		require.NotEmpty(t, text, string(locale))
		if other, dup := seen[text]; dup {
			t.Fatalf("%s and %s share the needs-update text %q", other, locale, text)
		}
		seen[text] = locale
	}
}

// The request language picks the needs-update text, and the English and Spanish texts say the node needs updating.
func TestNodeNeedsUpdateFollowsTheRequestLanguage(t *testing.T) {
	cases := map[i18n.Locale]string{i18n.En: "update", i18n.Es: "actualiz"}
	for locale, word := range cases {
		text := userMessage(i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true}), treeerrors.NodeNeedsUpdate())

		assert.Equal(t, msgNodeNeedsUpdate.In(locale), text)
		assert.Contains(t, text, word, string(locale))
	}
}
