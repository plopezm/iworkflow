package components

import (
	"context"

	"github.com/a-h/templ"

	ui "iworkflow/internal/core/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Roles of the model selects of the bot form.
const (
	roleChat      = "chat"
	roleEmbedding = "embedding"
)

// modelFieldID is the element of the model field of one role: the list replaces it, so it is the morph target.
func modelFieldID(role string, key string) string { return domID("bot-"+role+"-model", key) }

// modelSelectID is the model select of one role; a provider change sends its stored value with the request.
func modelSelectID(role string, key string) string { return domID("bot-"+role+"-select", key) }

// providerSelectID is the provider select of one role.
func providerSelectID(role string, key string) string { return domID("bot-"+role+"-provider", key) }

// modelFieldName is the form name of the model select of a role.
func modelFieldName(role string) string { return role + "_model" }

// modelSync is the sync element of one model field: its load and the provider change of its role queue on the field, so a newer
// request replaces the older one and a late stale answer is discarded. The roles keep their own fields.
func modelSync(role string, key string) string {
	return hostSelector(modelFieldID(role, key)) + ":replace"
}

// providerModelAttrs are the attributes of the provider select of a role: a change asks the list of the chosen provider and
// morphs only the model field, so the rest of the form (what was typed and not saved) stays as it is.
func providerModelAttrs(key string, role string) templ.Attributes {
	return templ.Attributes{
		"id":         providerSelectID(role, key),
		"hx-get":     state.BotModelsURL(role, key),
		"hx-trigger": "change",
		"hx-target":  hostSelector(modelFieldID(role, key)),
		"hx-swap":    "morph:outerHTML",
		"hx-sync":    modelSync(role, key),
		"hx-include": hostSelector(modelSelectID(role, key)),
	}
}

// modelFieldAttrs are the attributes of a model field that still has to load its list: it asks once after the page is shown, and
// the list morphs into the field. The fragment carries no triggers, so the morph leaves none behind. A field with nothing to load
// carries none.
func modelFieldAttrs(field state.ModelField) templ.Attributes {
	if !field.Loading {
		return nil
	}
	return templ.Attributes{
		"hx-get":     state.BotModelsURL(field.Role, field.Key),
		"hx-trigger": "load",
		"hx-target":  "this",
		"hx-swap":    "morph:outerHTML",
		"hx-sync":    modelSync(field.Role, field.Key),
		"hx-include": hostSelector(providerSelectID(field.Role, field.Key)) + ", " + hostSelector(modelSelectID(field.Role, field.Key)),
	}
}

// retryAttrs are the attributes of the retry control of a failed listing: it asks the same list again and morphs only the field, with
// the provider and the model the form holds, so a retry after the provider answers shows its list where the failure was.
func retryAttrs(field state.ModelField) templ.Attributes {
	return templ.Attributes{
		"hx-get":     state.BotModelsURL(field.Role, field.Key),
		"hx-trigger": "click",
		"hx-target":  hostSelector(modelFieldID(field.Role, field.Key)),
		"hx-swap":    "morph:outerHTML",
		"hx-sync":    modelSync(field.Role, field.Key),
		"hx-include": hostSelector(providerSelectID(field.Role, field.Key)) + ", " + hostSelector(modelSelectID(field.Role, field.Key)),
	}
}

// modelFieldOf is the field a form renders at once: the stored model, and the list at hand when there is one. The list still to be
// asked is the one of a chosen provider with no list at hand.
func modelFieldOf(key string, role string, providerID string, model string, models []string, listed bool) state.ModelField {
	return state.ModelField{Key: key, Role: role, ProviderID: providerID, Value: model, Models: models, Loading: providerID != "" && !listed}
}

// modelFieldLabel is the label of the model select of a role.
func modelFieldLabel(ctx context.Context, role string) string {
	if role == roleEmbedding {
		return msgBotEmbeddingModel.T(ctx)
	}
	return msgBotChatModel.T(ctx)
}

// modelPlaceholder is the empty first option of the model select: a chat model needs a provider first, and an embeddings model is
// only asked for an embeddings provider.
func modelPlaceholder(ctx context.Context, field state.ModelField) string {
	if field.ProviderID == "" {
		if field.Role == roleChat {
			return msgChooseProviderFirst.T(ctx)
		}
		return ""
	}
	if field.Value == "" {
		return msgChooseModel.T(ctx)
	}
	return ""
}

// modelChoices are the models the select offers: the listed ones, and the stored model first when the list does not offer it, so
// it stays selectable and says so.
func modelChoices(ctx context.Context, field state.ModelField) []ui.FormOption {
	listed := make(map[string]bool, len(field.Models))
	choices := make([]ui.FormOption, 0, len(field.Models)+1)
	for _, id := range field.Models {
		listed[id] = true
		choices = append(choices, ui.FormOption{Value: id, Label: id})
	}
	if field.Value != "" && !listed[field.Value] {
		stored := ui.FormOption{Value: field.Value, Label: field.Value + " " + msgModelNotListed.T(ctx)}
		choices = append([]ui.FormOption{stored}, choices...)
	}
	return choices
}

// embeddingChoices are the providers that serve embeddings, in the order the screen lists them.
func embeddingChoices(providers []state.ProviderOption) []ui.FormOption {
	choices := make([]ui.FormOption, 0, len(providers))
	for _, provider := range providers {
		if provider.Embeddings {
			choices = append(choices, ui.FormOption{Value: provider.ID, Label: provider.Name})
		}
	}
	return choices
}

// embeddingProviderValue is the value the embeddings select shows for a stored provider: the provider when it serves embeddings,
// otherwise "" (Ninguno), so a stored provider that cannot serve them is not kept silently.
func embeddingProviderValue(storedID string, providers []state.ProviderOption) string {
	for _, provider := range providers {
		if provider.ID == storedID && provider.Embeddings {
			return storedID
		}
	}
	return ""
}
