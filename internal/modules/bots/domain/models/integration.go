package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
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

// NewIntegrationAction validates the definition of an action. The schema is stored compact. A schema the arguments cannot be
// checked against is refused here, so the action never fails every call with a schema error.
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
	if _, err := parseArgumentSchema(schema); err != nil {
		return IntegrationAction{}, fmt.Errorf("%w: action %q has a schema the arguments cannot be checked against: %w", berrors.ErrInvalidIntegration, name, err)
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

// jsonTypeNames are the JSON Schema type names the checker knows.
var jsonTypeNames = map[string]bool{"string": true, "number": true, "integer": true, "boolean": true, "array": true, "object": true, "null": true}

// typeNames is the value of a "type" keyword: one type name, or a list of them (a value of any of them is accepted).
type typeNames []string

// UnmarshalJSON reads a type name or a list of type names.
func (n *typeNames) UnmarshalJSON(raw []byte) error {
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		*n = typeNames{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return fmt.Errorf("type must be a name or a list of names: %w", err)
	}
	*n = many
	return nil
}

// argumentProperty is the part of a property schema the checker reads: its types and its enum values.
type argumentProperty struct {
	Type typeNames         `json:"type"`
	Enum []json.RawMessage `json:"enum"`
}

// rawArgumentSchema is the object schema as it is written. additionalProperties is a boolean or a schema, so it is read apart.
type rawArgumentSchema struct {
	Required             []string                    `json:"required"`
	Properties           map[string]argumentProperty `json:"properties"`
	AdditionalProperties json.RawMessage             `json:"additionalProperties"`
}

// argumentSchema is the schema the checker enforces: the required keys, the properties, and what a key the schema does not name
// may be. extra, when set, is the schema its value must match.
type argumentSchema struct {
	required     []string
	properties   map[string]argumentProperty
	extraAllowed bool
	extra        *argumentProperty
}

// parseArgumentSchema reads the schema of the arguments of an action. It accepts the forms the checker enforces: required keys,
// properties with one type or a list of types and with enum values, and additionalProperties as a boolean or as a schema. Other
// keywords are left to the adapter. A form it cannot read is an error.
func parseArgumentSchema(schema json.RawMessage) (argumentSchema, error) {
	var raw rawArgumentSchema
	if err := json.Unmarshal(schema, &raw); err != nil {
		return argumentSchema{}, fmt.Errorf("the schema cannot be read: %w", err)
	}
	for name, property := range raw.Properties {
		if err := checkTypeNames(property.Type); err != nil {
			return argumentSchema{}, fmt.Errorf("property %q: %w", name, err)
		}
	}
	allowed, extra, err := parseAdditionalProperties(raw.AdditionalProperties)
	if err != nil {
		return argumentSchema{}, err
	}
	// An object schema that names no property and says nothing about other keys takes any key: JSON Schema accepts what it does not
	// name when additionalProperties is absent. A schema that declares properties keeps refusing the keys it does not name.
	if raw.Properties == nil && len(raw.AdditionalProperties) == 0 {
		allowed, extra = true, nil
	}
	return argumentSchema{required: raw.Required, properties: raw.Properties, extraAllowed: allowed, extra: extra}, nil
}

// parseAdditionalProperties reads additionalProperties. Absent or false refuses a key the schema does not name; true accepts it;
// a schema accepts it when its value matches the schema.
func parseAdditionalProperties(raw json.RawMessage) (bool, *argumentProperty, error) {
	if len(raw) == 0 {
		return false, nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, nil, fmt.Errorf("additionalProperties cannot be read: %w", err)
	}
	switch typed := value.(type) {
	case bool:
		return typed, nil, nil
	case map[string]any:
		var property argumentProperty
		if err := json.Unmarshal(raw, &property); err != nil {
			return false, nil, fmt.Errorf("additionalProperties cannot be read: %w", err)
		}
		if err := checkTypeNames(property.Type); err != nil {
			return false, nil, fmt.Errorf("additionalProperties: %w", err)
		}
		return true, &property, nil
	default:
		return false, nil, fmt.Errorf("additionalProperties must be a boolean or a schema")
	}
}

// checkTypeNames refuses a type that names no JSON type, and an empty list of types. An absent type accepts any value.
func checkTypeNames(names typeNames) error {
	if names == nil {
		return nil
	}
	if len(names) == 0 {
		return fmt.Errorf("type is an empty list")
	}
	for _, name := range names {
		if !jsonTypeNames[name] {
			return fmt.Errorf("type %q is not a JSON type", name)
		}
	}
	return nil
}

// ValidateActionArguments checks the arguments of an action against its schema: every required key is present, a key the schema
// does not name is refused unless additionalProperties allows it (and its value then matches the schema, when one is given), and
// each value has one of the declared types and is one of the enum values. Other keywords are left to the adapter. The error names
// the argument, never its value.
func ValidateActionArguments(schema json.RawMessage, args json.RawMessage) error {
	spec, err := parseArgumentSchema(schema)
	if err != nil {
		return fmt.Errorf("%w: %w", berrors.ErrInvalidIntegrationArguments, err)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(args, &values); err != nil || values == nil {
		return fmt.Errorf("%w: the arguments must be a JSON object", berrors.ErrInvalidIntegrationArguments)
	}
	for _, key := range spec.required {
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
		property, known := spec.properties[key]
		if !known {
			if !spec.extraAllowed {
				return fmt.Errorf("%w: argument %q is not in the schema", berrors.ErrInvalidIntegrationArguments, key)
			}
			if spec.extra != nil {
				if err := checkArgumentValue(key, *spec.extra, values[key]); err != nil {
					return err
				}
			}
			continue
		}
		if err := checkArgumentValue(key, property, values[key]); err != nil {
			return err
		}
	}
	return nil
}

// checkArgumentValue checks one value against its declared types and its enum.
func checkArgumentValue(key string, property argumentProperty, raw json.RawMessage) error {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("%w: argument %q is not valid JSON", berrors.ErrInvalidIntegrationArguments, key)
	}
	if !argumentMatchesAny(property.Type, value) {
		return fmt.Errorf("%w: argument %q must be %s", berrors.ErrInvalidIntegrationArguments, key, strings.Join(property.Type, " or "))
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

// argumentMatchesAny reports whether value has one of the JSON type names. No names accept any value.
func argumentMatchesAny(names typeNames, value any) bool {
	if len(names) == 0 {
		return true
	}
	for _, name := range names {
		if argumentMatchesType(name, value) {
			return true
		}
	}
	return false
}

// argumentMatchesType reports whether value has the JSON type name.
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
