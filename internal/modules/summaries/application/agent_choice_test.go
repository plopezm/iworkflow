package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

func sampleCatalog() *fakeCatalog {
	return &fakeCatalog{
		runtimes: []string{"pi", "claude"},
		models:   map[string][]string{"pi": {"anthropic/haiku", "anthropic/opus"}, "claude": {"sonnet"}},
		thinking: map[string][]string{"pi": {"low", "high"}, "claude": {"medium"}},
	}
}

func TestSetAgentChoiceStoresAValidChoice(t *testing.T) {
	settings := &fakeSettings{}

	err := application.NewSetAgentChoice(settings, sampleCatalog()).Execute(context.Background(), outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"})

	require.NoError(t, err)
	assert.Equal(t, outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"}, settings.choice)
}

func TestSetAgentChoiceDropsAModelThatDoesNotFit(t *testing.T) {
	tests := map[string]outbound.AgentChoice{
		"model of another runtime": {Runtime: "claude", Model: "anthropic/haiku"},
		"model without a runtime":  {Model: "anthropic/haiku"},
	}
	for name, choice := range tests {
		t.Run(name, func(t *testing.T) {
			settings := &fakeSettings{}

			err := application.NewSetAgentChoice(settings, sampleCatalog()).Execute(context.Background(), choice)

			require.NoError(t, err)
			assert.Equal(t, outbound.AgentChoice{Runtime: choice.Runtime}, settings.choice)
		})
	}
}

func TestSetAgentChoiceStoresAThinkingLevelTheRuntimeOffers(t *testing.T) {
	settings := &fakeSettings{}

	err := application.NewSetAgentChoice(settings, sampleCatalog()).Execute(context.Background(), outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "high"})

	require.NoError(t, err)
	assert.Equal(t, outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "high"}, settings.choice)
}

// A thinking level the runtime does not offer is dropped, as is any thinking without a runtime.
func TestSetAgentChoiceDropsAThinkingLevelThatDoesNotFit(t *testing.T) {
	tests := map[string]outbound.AgentChoice{
		"level of another runtime": {Runtime: "claude", Thinking: "high"},
		"level the runtime lacks":  {Runtime: "pi", Thinking: "ultra"},
		"level without a runtime":  {Thinking: "high"},
	}
	for name, choice := range tests {
		t.Run(name, func(t *testing.T) {
			settings := &fakeSettings{}

			err := application.NewSetAgentChoice(settings, sampleCatalog()).Execute(context.Background(), choice)

			require.NoError(t, err)
			assert.Equal(t, outbound.AgentChoice{Runtime: choice.Runtime}, settings.choice)
		})
	}
}

// An effort lookup that fails on save drops the level, as the model does, and still stores the agent.
func TestSetAgentChoiceDropsTheEffortWhenItsLookupFails(t *testing.T) {
	settings := &fakeSettings{}
	catalog := sampleCatalog()
	catalog.thinkingErr = errors.New("no cli")

	err := application.NewSetAgentChoice(settings, catalog).Execute(context.Background(), outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "high"})

	require.NoError(t, err)
	assert.Equal(t, outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"}, settings.choice)
}

func TestSetAgentChoiceRejectsARuntimeThatIsNotInstalled(t *testing.T) {
	previous := outbound.AgentChoice{Runtime: "pi", Model: "anthropic/opus"}
	settings := &fakeSettings{choice: previous}

	err := application.NewSetAgentChoice(settings, sampleCatalog()).Execute(context.Background(), outbound.AgentChoice{Runtime: "ghost"})

	require.ErrorIs(t, err, application.ErrUnknownAgent)
	assert.Equal(t, previous, settings.choice, "a rejected choice leaves the stored one unchanged")
}

func TestSetAgentChoiceReportsAStoreFailure(t *testing.T) {
	err := application.NewSetAgentChoice(&fakeSettings{choiceErr: errors.New("locked")}, sampleCatalog()).Execute(context.Background(), outbound.AgentChoice{Runtime: "pi"})

	require.Error(t, err)
}

func TestGetAgentChoiceOffersTheModelsOfTheChosenRuntime(t *testing.T) {
	settings := &fakeSettings{choice: outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"}}

	options, err := application.NewGetAgentChoice(settings, sampleCatalog()).Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, application.AgentOptions{
		Choice:   settings.choice,
		Runtimes: []string{"pi", "claude"},
		Models:   []string{"anthropic/haiku", "anthropic/opus"},
		Thinking: []string{"low", "high"},
	}, options)
}

func TestGetAgentChoiceWithoutRuntimeOffersNoModels(t *testing.T) {
	options, err := application.NewGetAgentChoice(&fakeSettings{}, sampleCatalog()).Execute(context.Background())

	require.NoError(t, err)
	assert.Empty(t, options.Models)
	assert.Empty(t, options.Thinking, "no levels without a runtime")
	assert.Equal(t, []string{"pi", "claude"}, options.Runtimes)
}

func TestGetAgentChoiceSurvivesACatalogFailure(t *testing.T) {
	settings := &fakeSettings{choice: outbound.AgentChoice{Runtime: "pi"}}

	options, err := application.NewGetAgentChoice(settings, &fakeCatalog{err: errors.New("no cli")}).Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, settings.choice, options.Choice, "the stored choice is still shown")
	assert.Empty(t, options.Runtimes)
	assert.Empty(t, options.Models)
	assert.Empty(t, options.Thinking)
}

func TestGetAgentChoiceFailsWhenTheChoiceCannotBeRead(t *testing.T) {
	_, err := application.NewGetAgentChoice(&fakeSettings{choiceErr: errors.New("locked")}, sampleCatalog()).Execute(context.Background())

	require.Error(t, err)
}
