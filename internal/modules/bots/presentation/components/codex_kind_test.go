package components

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The codex kind is offered with the other protocols, and a codex row shows no key badge: it stores no key.
func TestCodexKindIsOfferedAndLabelled(t *testing.T) {
	ctx := context.Background()
	values := []string{}
	for _, option := range kindOptions(ctx) {
		values = append(values, option.Value)
	}

	assert.Contains(t, values, "codex")
	assert.NotEmpty(t, kindText(ctx, "codex"))
	assert.NotEqual(t, kindText(ctx, "openai"), kindText(ctx, "codex"))
	assert.True(t, providerIsSubscription("codex"), "the editor offers no credential field for codex")
}

// A codex row shows neither key badge: it stores no key. renderES renders the Spanish labels.
func TestCodexRowShowsNoKeyBadge(t *testing.T) {
	html := renderES(t, providerRow(state.ProviderRow{ID: "cx", Name: "Codex", Kind: "codex"}))

	assert.NotContains(t, html, msgNoKey.Es)
	assert.NotContains(t, html, msgKeySet.Es)
}
