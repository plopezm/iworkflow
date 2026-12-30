package components

import (
	"bytes"
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// The model selects of the bot form are filled with the models of the chosen provider. The editor renders the stored values
// at once and asks for the lists after the page has loaded; a provider change morphs only the model field. The embeddings
// provider offers only the providers that serve embeddings, and "Ninguno" first.

func renderEditor(t *testing.T, form state.BotForm, providers []state.ProviderOption, key string) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang=en"))
	var out bytes.Buffer
	require.NoError(t, BotEditor(form, providers, "/save", "#target", "/cancel", "#target", key).Render(ctx, &out))
	return out.String()
}

// embeddingSelect is the embeddings provider select of the editor, so an assertion on its options cannot match the chat select.
func embeddingSelect(t *testing.T, html string) string {
	t.Helper()
	start := strings.Index(html, `name="embedding_provider"`)
	require.NotEqual(t, -1, start, "the editor has the embeddings provider select")
	end := strings.Index(html[start:], "</select>")
	require.NotEqual(t, -1, end)
	return html[start : start+end]
}

func renderField(t *testing.T, field state.ModelField) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang=en"))
	var out bytes.Buffer
	require.NoError(t, BotModelField(field).Render(ctx, &out))
	return out.String()
}

// TestModelURLNamesTheRoleAndTheBot: the list endpoint is asked with the role of the field and the bot it belongs to.
func TestModelURLNamesTheRoleAndTheBot(t *testing.T) {
	assert.Equal(t, "/bots/models?key=b1&role=chat", state.BotModelsURL("chat", "b1"))
	assert.Equal(t, "/bots/models?key=&role=embedding", state.BotModelsURL("embedding", ""))
	parsed, err := url.Parse(state.BotModelsURL("chat", "b 1"))
	require.NoError(t, err)
	assert.Equal(t, "b 1", parsed.Query().Get("key"), "the bot id is escaped in the URL")
}

// TestStoredChatModelLoadsItsListAfterThePageLoads: the stored model is already in the select, so the form submits it before
// the list arrives, and the list replaces the field once.
func TestStoredChatModelLoadsItsListAfterThePageLoads(t *testing.T) {
	html := renderEditor(t, state.BotForm{Existing: true, ChatProviderID: "p1", ChatModel: "llama3"}, []state.ProviderOption{{ID: "p1", Name: "Local"}}, "b1")

	field := domID("bot-chat-model", "b1")
	assert.Contains(t, html, `<select class="input" name="chat_model"`, "the chat model is a select, not free text")
	assert.Contains(t, html, `<option value="llama3" selected>`, "the stored model is selectable and selected")
	assert.Contains(t, html, `id="`+field+`"`, "the field has its own element")
	assert.Contains(t, html, `hx-trigger="load"`, "the list is asked after the page loads")
	assert.Contains(t, html, `hx-get="/bots/models?key=b1&amp;role=chat"`)
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`, "the list morphs into the field, so the bots screens keep their morph swaps")
	assert.Contains(t, html, `hx-include="#`+domID("bot-chat-provider", "b1")+`, #`+domID("bot-chat-select", "b1")+`"`, "the load sends the provider and the stored model")
}

// TestNoProviderNoListRequest: without a provider the chat field waits for one and asks nothing.
func TestNoProviderNoListRequest(t *testing.T) {
	html := renderEditor(t, state.BotForm{}, []state.ProviderOption{{ID: "p1", Name: "Local"}}, "")

	assert.NotContains(t, html, `hx-trigger="load"`)
	assert.Contains(t, html, `name="chat_model"`)
}

// TestProviderChangeMorphsOnlyTheModelField: the provider select asks for the list of its provider and morphs the field, so the
// rest of the form (unsaved fields included) is left as it is.
func TestProviderChangeMorphsOnlyTheModelField(t *testing.T) {
	html := renderEditor(t, state.BotForm{}, []state.ProviderOption{{ID: "p1", Name: "Local"}}, "k")

	assert.Contains(t, html, `hx-get="/bots/models?key=k&amp;role=chat"`)
	assert.Contains(t, html, `hx-trigger="change"`)
	assert.Contains(t, html, `hx-target="#`+domID("bot-chat-model", "k")+`"`)
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`, "a provider change swaps the field by morph")
	assert.Contains(t, html, `hx-include="#`+domID("bot-chat-select", "k")+`"`, "the stored model travels with the request")
}

// TestProviderChangeAndLoadShareOneSyncElement: the load of a model field and the provider change of its role queue on the field
// (hx-sync), so a newer request replaces the older one and a late stale answer is discarded. Each role keeps its own element.
func TestProviderChangeAndLoadShareOneSyncElement(t *testing.T) {
	providers := []state.ProviderOption{{ID: "p1", Name: "Local", Embeddings: true}}
	html := renderEditor(t, state.BotForm{Existing: true, ChatProviderID: "p1", ChatModel: "llama3", EmbeddingProviderID: "p1", EmbeddingModel: "nomic-embed"}, providers, "k")

	for _, role := range []string{"chat", "embedding"} {
		sync := `hx-sync="#` + domID("bot-"+role+"-model", "k") + `:replace"`
		assert.Equal(t, 2, strings.Count(html, sync), "the %s load and provider change share the field's sync element", role)
	}
}

// TestEmbeddingProviderOffersOnlyEmbeddingProvidersAndNoneFirst: a chat-only provider is not offered for embeddings, and "Ninguno"
// (the empty value) is the first option.
func TestEmbeddingProviderOffersOnlyEmbeddingProvidersAndNoneFirst(t *testing.T) {
	providers := []state.ProviderOption{{ID: "p1", Name: "Local", Embeddings: true}, {ID: "p2", Name: "Claude Sub", Embeddings: false}}
	html := renderEditor(t, state.BotForm{}, providers, "k")
	select_ := embeddingSelect(t, html)

	none := strings.Index(select_, `<option value=""`)
	local := strings.Index(select_, `<option value="p1"`)
	require.NotEqual(t, -1, none, "the embeddings select offers the empty option")
	assert.Less(t, none, local, "the empty option is first")
	assert.NotContains(t, select_, `value="p2"`, "a provider without embeddings is not offered")
}

// TestStoredEmbeddingProviderWithoutEmbeddingsShowsNone: a stored provider that cannot serve embeddings shows as "Ninguno", and no
// embeddings model is asked for, so nothing invalid is kept silently.
func TestStoredEmbeddingProviderWithoutEmbeddingsShowsNone(t *testing.T) {
	providers := []state.ProviderOption{{ID: "p1", Name: "Local", Embeddings: true}, {ID: "p2", Name: "Claude Sub", Embeddings: false}}
	html := renderEditor(t, state.BotForm{EmbeddingProviderID: "p2", EmbeddingModel: "old"}, providers, "k")

	assert.Contains(t, embeddingSelect(t, html), `<option value="" selected>`, "Ninguno is selected instead of the unsupported provider")
	assert.NotContains(t, html, `name="embedding_model"`, "no embeddings model is asked when there is no embeddings provider")
}

// TestEmbeddingModelFieldAsksOnlyWithAProvider: choosing an embeddings provider asks for its list; with "Ninguno" the field is empty.
func TestEmbeddingModelFieldAsksOnlyWithAProvider(t *testing.T) {
	providers := []state.ProviderOption{{ID: "p1", Name: "Local", Embeddings: true}}
	html := renderEditor(t, state.BotForm{EmbeddingProviderID: "p1", EmbeddingModel: "nomic-embed"}, providers, "k")

	assert.Contains(t, html, `hx-get="/bots/models?key=k&amp;role=embedding"`)
	assert.Contains(t, html, `<option value="nomic-embed" selected>`)
}

// TestBotModelFieldListsTheModelsAndKeepsTheStoredOne: the select offers the listed models; a stored model the provider no longer
// lists stays selected and says so.
func TestBotModelFieldListsTheModelsAndKeepsTheStoredOne(t *testing.T) {
	html := renderField(t, state.ModelField{Key: "k", Role: "chat", Value: "old-model", Models: []string{"llama3", "qwen"}})

	assert.Contains(t, html, `<option value="llama3">`)
	assert.Contains(t, html, `<option value="qwen">`)
	assert.Contains(t, html, `<option value="old-model" selected>`, "the stored model stays selected")
	assert.NotContains(t, html, `hx-trigger="load"`, "a fragment does not ask again")
}

// TestBotModelFieldShowsTheListingFailure: a failed listing is shown in the form, with the stored model still selectable.
func TestBotModelFieldShowsTheListingFailure(t *testing.T) {
	html := renderField(t, state.ModelField{Key: "k", Role: "chat", Value: "llama3", Failure: "listing timed out"})

	assert.Contains(t, html, "listing timed out")
	assert.Contains(t, html, `<option value="llama3" selected>`)
}

// TestBotModelFieldWithoutProviderIsEmptyForEmbeddings: the embeddings field of a bot with no embeddings provider is only its element.
func TestBotModelFieldWithoutProviderIsEmptyForEmbeddings(t *testing.T) {
	html := renderField(t, state.ModelField{Key: "k", Role: "embedding"})

	assert.Contains(t, html, `id="`+domID("bot-embedding-model", "k")+`"`)
	assert.NotContains(t, html, "<select")
}

// A form whose provider list is already at hand shows its models at once: the field asks for nothing and says nothing is loading.
func TestEditorShowsAPreloadedListAtOnceWithoutAskingForIt(t *testing.T) {
	providers := []state.ProviderOption{{ID: "p", Name: "Proveedor"}}
	form := state.BotForm{ChatProviderID: "p", ChatModel: "llama3", ChatModels: []string{"llama3", "qwen2"}, ChatListed: true}

	html := renderEditor(t, form, providers, "k")

	assert.Contains(t, html, `value="qwen2"`, "the preloaded models are the options of the select")
	assert.NotContains(t, html, `hx-trigger="load"`, "a ready list is not asked again after the page loads")
	assert.NotContains(t, html, "Loading models", "the field does not say it is loading")
}

// retryControl is the element of the retry control of a model field, so an assertion on its attributes cannot match another control.
func retryControl(t *testing.T, html string) string {
	t.Helper()
	start := strings.Index(html, "data-bot-retry")
	require.NotEqual(t, -1, start, "the failed field offers a retry")
	end := strings.Index(html[start:], ">")
	require.NotEqual(t, -1, end)
	return html[start : start+end]
}

// A failed listing offers a retry in its field: it asks the same list again, morphs only the field, and sends the provider and the
// model the form holds.
func TestBotModelFieldOffersARetryForAFailedListing(t *testing.T) {
	html := renderField(t, state.ModelField{Key: "k", Role: "chat", ProviderID: "p", Value: "llama3", Failure: "listing timed out"})

	control := retryControl(t, html)
	assert.Contains(t, control, `hx-get="/bots/models?`)
	assert.Contains(t, control, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, control, `hx-include="`)
	assert.Contains(t, html, ">Retry</button>", "the control says Retry")
}

// Without a failure there is nothing to retry, and a field without a provider has no list to ask again.
func TestBotModelFieldOffersNoRetryWithoutAFailure(t *testing.T) {
	assert.NotContains(t, renderField(t, state.ModelField{Key: "k", Role: "chat", ProviderID: "p", Models: []string{"a"}}), "data-bot-retry")
	assert.NotContains(t, renderField(t, state.ModelField{Key: "k", Role: "chat", Failure: "x"}), "data-bot-retry")
}

// The retry label is the language of the screen, in every language.
func TestRetryIsTranslatedInEveryLanguage(t *testing.T) {
	want := map[string]string{"en": "Retry", "es": "Reintentar", "zh": "重试", "de": "Erneut versuchen", "fr": "Réessayer"}
	for code, text := range want {
		ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang="+code))
		assert.Equal(t, text, msgRetryModels.T(ctx), code)
	}
}
