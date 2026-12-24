package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// IntegrationAccess tells whether an action only reads external data or also writes it.
type IntegrationAccess string

const (
	// AccessRead reads external data. It runs without asking the user.
	AccessRead IntegrationAccess = "read"
	// AccessWrite creates, changes or sends external data. It waits for the user's approval.
	AccessWrite IntegrationAccess = "write"
)

// Limits of an integration definition.
const (
	// maxActionSchemaBytes caps the JSON Schema of the arguments of one action.
	maxActionSchemaBytes int = 8 << 10
	// maxActionDescriptionRunes caps the description of one action.
	maxActionDescriptionRunes int = 300
)

// integrationName is a safe identifier of an integration or of one of its actions: it is part of the approval scope, so it
// uses only the characters a scope allows.
var integrationName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

// ValidIntegrationName reports whether name can name an integration or an action.
func ValidIntegrationName(name string) bool { return integrationName.MatchString(name) }

// IntegrationAction is one typed action of an integration: its name, what it does, whether it reads or writes, and the JSON
// Schema of its arguments, which is an object.
type IntegrationAction struct {
	name        string
	description string
	access      IntegrationAccess
	schema      json.RawMessage
}

// NewIntegrationAction validates the definition of an action. The schema is stored compact.
func NewIntegrationAction(name string, description string, access IntegrationAccess, schema json.RawMessage) (IntegrationAction, error) {
	if !ValidIntegrationName(name) {
		return IntegrationAction{}, fmt.Errorf("%w: action %q must be lower-case letters, digits and '_', starting with a letter", berrors.ErrInvalidIntegration, name)
	}
	if utf8.RuneCountInString(description) == 0 || utf8.RuneCountInString(description) > maxActionDescriptionRunes {
		return IntegrationAction{}, fmt.Errorf("%w: action %q needs a description of at most %d characters", berrors.ErrInvalidIntegration, name, maxActionDescriptionRunes)
	}
	if access != AccessRead && access != AccessWrite {
		return IntegrationAction{}, fmt.Errorf("%w: action %q must be read or write", berrors.ErrInvalidIntegration, name)
	}
	if len(schema) == 0 || len(schema) > maxActionSchemaBytes {
		return IntegrationAction{}, fmt.Errorf("%w: action %q needs a schema of at most %d bytes", berrors.ErrInvalidIntegration, name, maxActionSchemaBytes)
	}
	var object map[string]any
	if err := json.Unmarshal(schema, &object); err != nil || object == nil || object["type"] != "object" {
		return IntegrationAction{}, fmt.Errorf("%w: action %q needs a JSON Schema object of type object", berrors.ErrInvalidIntegration, name)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, schema); err != nil {
		return IntegrationAction{}, fmt.Errorf("%w: action %q has a schema that is not JSON: %w", berrors.ErrInvalidIntegration, name, err)
	}
	return IntegrationAction{name: name, description: description, access: access, schema: json.RawMessage(compact.Bytes())}, nil
}

// Name is the name the model calls the action by.
func (a IntegrationAction) Name() string { return a.name }

// Description says what the action does, for the model.
func (a IntegrationAction) Description() string { return a.description }

// Access tells whether the action reads or writes.
func (a IntegrationAction) Access() IntegrationAccess { return a.access }

// Schema is the JSON Schema of the arguments, compact.
func (a IntegrationAction) Schema() json.RawMessage { return append(json.RawMessage(nil), a.schema...) }

// argumentSchema is the part of a JSON Schema that ValidateActionArguments checks: the object's keys and their types.
type argumentSchema struct {
	Required             []string                    `json:"required"`
	Properties           map[string]argumentProperty `json:"properties"`
	AdditionalProperties *bool                       `json:"additionalProperties"`
}

type argumentProperty struct {
	Type string            `json:"type"`
	Enum []json.RawMessage `json:"enum"`
}

// ValidateActionArguments checks the arguments of an action against its schema, for the keys the schema names: every required
// key is present, no key is unknown unless the schema allows it, and each value has the declared type and is one of the enum
// values. Other keywords are left to the adapter. The error names the argument, never its value.
func ValidateActionArguments(schema json.RawMessage, args json.RawMessage) error {
	var spec argumentSchema
	if err := json.Unmarshal(schema, &spec); err != nil {
		return fmt.Errorf("%w: the action schema cannot be read", berrors.ErrInvalidIntegrationArguments)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(args, &values); err != nil || values == nil {
		return fmt.Errorf("%w: the arguments must be a JSON object", berrors.ErrInvalidIntegrationArguments)
	}
	for _, key := range spec.Required {
		if _, ok := values[key]; !ok {
			return fmt.Errorf("%w: argument %q is required", berrors.ErrInvalidIntegrationArguments, key)
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		property, known := spec.Properties[key]
		if !known {
			if spec.AdditionalProperties != nil && *spec.AdditionalProperties {
				continue
			}
			return fmt.Errorf("%w: argument %q is not in the schema", berrors.ErrInvalidIntegrationArguments, key)
		}
		if err := checkArgumentValue(key, property, values[key]); err != nil {
			return err
		}
	}
	return nil
}

// checkArgumentValue checks one value against its declared type and enum.
func checkArgumentValue(key string, property argumentProperty, raw json.RawMessage) error {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("%w: argument %q is not valid JSON", berrors.ErrInvalidIntegrationArguments, key)
	}
	if !argumentMatchesType(property.Type, value) {
		return fmt.Errorf("%w: argument %q must be %s", berrors.ErrInvalidIntegrationArguments, key, property.Type)
	}
	if len(property.Enum) == 0 {
		return nil
	}
	for _, option := range property.Enum {
		var allowed any
		if err := json.Unmarshal(option, &allowed); err == nil && reflect.DeepEqual(allowed, value) {
			return nil
		}
	}
	return fmt.Errorf("%w: argument %q is not one of the allowed values", berrors.ErrInvalidIntegrationArguments, key)
}

// argumentMatchesType reports whether value has the JSON type name. An empty or unknown name accepts any value.
func argumentMatchesType(name string, value any) bool {
	switch name {
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "number":
		_, ok := value.(float64)
		return ok
	case "integer":
		number, ok := value.(float64)
		return ok && number == float64(int64(number))
	case "array":
		_, ok := value.([]any)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "null":
		return value == nil
	default:
		return true
	}
}
