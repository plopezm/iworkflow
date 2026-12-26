package models_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestToolsetsIncludeIntegrationsAndNewBotsDoNotEnableIt(t *testing.T) {
	assert.Contains(t, models.Toolsets(), models.ToolIntegrations)
	assert.Equal(t, models.Toolset("integrations"), models.ToolIntegrations)

	bot, err := models.NewBot("alpha", models.BotSpec{
		Name: "alpha", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/alpha",
		Toolsets: []models.Toolset{models.ToolWeb},
	})
	require.NoError(t, err)
	assert.False(t, bot.Has(models.ToolIntegrations), "a bot without the toolset is not given the integrations tool")
}

func TestNewIntegrationActionRejectsInvalidDefinitions(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"repo":{"type":"string"}}}`)
	cases := map[string]struct {
		name, description string
		access            models.IntegrationAccess
		schema            json.RawMessage
	}{
		"empty name":        {"", "d", models.AccessRead, schema},
		"name with a space": {"list issues", "d", models.AccessRead, schema},
		"upper case name":   {"ListIssues", "d", models.AccessRead, schema},
		"no description":    {"list_issues", "", models.AccessRead, schema},
		"unknown access":    {"list_issues", "d", models.IntegrationAccess("delete"), schema},
		"schema not object": {"list_issues", "d", models.AccessRead, json.RawMessage(`["repo"]`)},
		"schema not JSON":   {"list_issues", "d", models.AccessRead, json.RawMessage(`{`)},
		"schema missing":    {"list_issues", "d", models.AccessRead, nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := models.NewIntegrationAction(c.name, c.description, c.access, c.schema)
			assert.ErrorIs(t, err, berrors.ErrInvalidIntegration)
		})
	}
}

func TestNewIntegrationActionKeepsItsDefinition(t *testing.T) {
	action, err := models.NewIntegrationAction("create_issue", "Create an issue.", models.AccessWrite,
		json.RawMessage(" {\"type\": \"object\",\n \"required\": [\"repo\"]} "))
	require.NoError(t, err)
	assert.Equal(t, "create_issue", action.Name())
	assert.Equal(t, "Create an issue.", action.Description())
	assert.Equal(t, models.AccessWrite, action.Access())
	assert.JSONEq(t, `{"type":"object","required":["repo"]}`, string(action.Schema()))
}

func TestValidateActionArgumentsAcceptsWhatTheSchemaAllows(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{
		"repo":{"type":"string"},
		"state":{"type":"string","enum":["open","closed"]},
		"limit":{"type":"integer"},
		"draft":{"type":"boolean"},
		"ratio":{"type":"number"},
		"labels":{"type":"array"},
		"meta":{"type":"object"}},
		"required":["repo"]}`)
	for _, args := range []string{
		`{"repo":"owner/repo"}`,
		`{"repo":"owner/repo","state":"closed","limit":10,"draft":false,"ratio":0.5,"labels":["a"],"meta":{}}`,
		`{"repo":"owner/repo","limit":10.0}`,
	} {
		assert.NoError(t, models.ValidateActionArguments(schema, json.RawMessage(args)), args)
	}
}

func TestValidateActionArgumentsRefusesWhatTheSchemaForbids(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{
		"repo":{"type":"string"},
		"state":{"type":"string","enum":["open","closed"]},
		"limit":{"type":"integer"}},
		"required":["repo"]}`)
	cases := map[string]string{
		"not an object":    `"owner/repo"`,
		"null":             `null`,
		"array":            `["owner/repo"]`,
		"missing required": `{"state":"open"}`,
		"wrong type":       `{"repo":3}`,
		"not an integer":   `{"repo":"o/r","limit":1.5}`,
		"outside the enum": `{"repo":"o/r","state":"merged"}`,
		"unknown key":      `{"repo":"o/r","force":true}`,
		"malformed":        `{"repo":`,
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			err := models.ValidateActionArguments(schema, json.RawMessage(args))
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidIntegrationArguments)
		})
	}
}

func TestValidateActionArgumentsAllowsUnknownKeysOnlyWhenTheSchemaSaysSo(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"repo":{"type":"string"}},"additionalProperties":true}`)
	assert.NoError(t, models.ValidateActionArguments(schema, json.RawMessage(`{"repo":"o/r","extra":1}`)))
}

func TestValidateActionArgumentsDoesNotEchoTheValue(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"title":{"type":"integer"}},"required":["title"]}`)
	err := models.ValidateActionArguments(schema, json.RawMessage(`{"title":"ghp_SECRETVALUE0123456789"}`))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "ghp_SECRETVALUE")
}
