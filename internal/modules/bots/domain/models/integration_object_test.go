package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An object schema that declares no properties takes any arguments: JSON Schema accepts a key the schema does not name when
// additionalProperties is absent, so a tool with such a schema is not failed on every call.
func TestObjectSchemaWithoutPropertiesAcceptsArguments(t *testing.T) {
	schema := json.RawMessage(`{"type":"object"}`)
	require.NoError(t, ValidateActionArguments(schema, json.RawMessage(`{}`)))
	require.NoError(t, ValidateActionArguments(schema, json.RawMessage(`{"query":"x","limit":3,"nested":{"a":[1]}}`)))
}

func TestObjectSchemaWithPropertiesStillRefusesUnknownKeys(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{}}`)
	require.NoError(t, ValidateActionArguments(schema, json.RawMessage(`{}`)))
	assert.Error(t, ValidateActionArguments(schema, json.RawMessage(`{"query":"x"}`)))
}

func TestObjectSchemaWithoutPropertiesStillHonoursAnExplicitRefusal(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false}`)
	assert.Error(t, ValidateActionArguments(schema, json.RawMessage(`{"query":"x"}`)))
}
