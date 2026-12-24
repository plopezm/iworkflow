package bots_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// A schema may give a property a list of types, and the extra keys a schema of their own: both are checked. Before, such a
// schema failed every call, because the checker read only one type name and only a boolean for the extra keys.
func TestIntegrationSchemaTypeListsAndTypedExtraKeysAreChecked(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"note":{"type":["string","null"]},"count":{"type":["integer","string"]}},` +
		`"required":["note"],"additionalProperties":{"type":"string"}}`)
	action, err := models.NewIntegrationAction("update", "Update a note.", models.AccessWrite, schema)
	require.NoError(t, err)

	for _, args := range []string{`{"note":"x"}`, `{"note":null}`, `{"note":"x","count":3}`, `{"note":"x","count":"3"}`, `{"note":"x","tag":"a"}`} {
		assert.NoError(t, models.ValidateActionArguments(action.Schema(), json.RawMessage(args)), args)
	}
	refused := map[string]string{
		"a note of another type":     `{"note":3}`,
		"a count of another type":    `{"note":"x","count":true}`,
		"an extra key of other type": `{"note":"x","tag":3}`,
	}
	for name, args := range refused {
		assert.ErrorIs(t, models.ValidateActionArguments(action.Schema(), json.RawMessage(args)), berrors.ErrInvalidIntegrationArguments, name)
	}
}

// PRESERVE: additionalProperties false still refuses an unknown key, and true still accepts any.
func TestIntegrationSchemaAdditionalPropertiesBooleansKeepTheirMeaning(t *testing.T) {
	closed, err := models.NewIntegrationAction("closed", "A closed action.", models.AccessRead,
		json.RawMessage(`{"type":"object","properties":{"repo":{"type":"string"}},"additionalProperties":false}`))
	require.NoError(t, err)
	assert.ErrorIs(t, models.ValidateActionArguments(closed.Schema(), json.RawMessage(`{"repo":"o/r","x":1}`)), berrors.ErrInvalidIntegrationArguments)

	open, err := models.NewIntegrationAction("open", "An open action.", models.AccessRead,
		json.RawMessage(`{"type":"object","properties":{"repo":{"type":"string"}},"additionalProperties":true}`))
	require.NoError(t, err)
	assert.NoError(t, models.ValidateActionArguments(open.Schema(), json.RawMessage(`{"repo":"o/r","x":[1,{"y":2}]}`)))
}

// A form the checker cannot read is refused when the action is registered, not on every call.
func TestIntegrationSchemaFormsThatCannotBeCheckedAreRefusedAtRegistration(t *testing.T) {
	refused := map[string]string{
		"a type name that does not exist":           `{"type":"object","properties":{"a":{"type":"str"}}}`,
		"an empty list of types":                    `{"type":"object","properties":{"a":{"type":[]}}}`,
		"a type that is neither a name nor a list":  `{"type":"object","properties":{"a":{"type":3}}}`,
		"an enum that is not a list":                `{"type":"object","properties":{"a":{"type":"string","enum":"x"}}}`,
		"additionalProperties as a number":          `{"type":"object","additionalProperties":3}`,
		"additionalProperties with an unknown type": `{"type":"object","additionalProperties":{"type":"str"}}`,
	}
	for name, schema := range refused {
		_, err := models.NewIntegrationAction("act", "An action.", models.AccessRead, json.RawMessage(schema))
		assert.ErrorIs(t, err, berrors.ErrInvalidIntegration, name)
	}
}
