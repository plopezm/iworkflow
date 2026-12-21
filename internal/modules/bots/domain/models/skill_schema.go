package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// maxSkillInputBytes caps the input a model may send to a script skill.
const maxSkillInputBytes = 64 << 10

// The input schema of a script skill is a small subset of JSON Schema, enforced here and nowhere else. The top level is
// an object with "properties" and "required"; each property is a string, integer, number or boolean with optional
// "enum", "minimum" and "maximum" (numbers only) and "maxLength" (strings only). Undeclared properties are refused.
// Any other keyword is refused when the skill is created, so a schema never silently means less than it says.
const (
	typeString  = "string"
	typeInteger = "integer"
	typeNumber  = "number"
	typeBoolean = "boolean"
)

// CheckSkillSchema reports whether schema is an input schema this package can enforce. It fails with ErrInvalidSkill and
// names the first keyword or value it cannot accept.
func CheckSkillSchema(schema string) error {
	if len(schema) > maxSkillSchemaBytes {
		return invalidSkill("input schema: too large, at most 16 KiB")
	}
	root, err := decodeObject([]byte(schema))
	if err != nil {
		return invalidSkill("input schema: must be a JSON object")
	}
	if err := checkAllowedKeys(root, "top level", "type", "properties", "required", "description", "title"); err != nil {
		return err
	}
	if root["type"] != "object" {
		return invalidSkill(`input schema: the top level type must be "object"`)
	}
	if err := checkAnnotations(root); err != nil {
		return err
	}
	properties, err := optionalObject(root, "properties")
	if err != nil {
		return err
	}
	for name, value := range properties {
		spec, ok := value.(map[string]any)
		if !ok {
			return invalidSkill(fmt.Sprintf("input schema: property %q must be an object", name))
		}
		if err := checkProperty(name, spec); err != nil {
			return err
		}
	}
	required, err := optionalArray(root, "required")
	if err != nil {
		return err
	}
	for _, item := range required {
		name, ok := item.(string)
		if !ok {
			return invalidSkill("input schema: required must list property names")
		}
		if _, declared := properties[name]; !declared {
			return invalidSkill(fmt.Sprintf("input schema: required property %q is not declared", name))
		}
	}
	return nil
}

// checkProperty validates the schema of one property.
func checkProperty(name string, spec map[string]any) error {
	where := fmt.Sprintf("property %q", name)
	if err := checkAllowedKeys(spec, where, "type", "enum", "minimum", "maximum", "maxLength", "description", "title"); err != nil {
		return err
	}
	kind, ok := spec["type"].(string)
	if !ok {
		return invalidSkill(fmt.Sprintf("input schema: %s needs a type", where))
	}
	switch kind {
	case typeString, typeInteger, typeNumber, typeBoolean:
	default:
		return invalidSkill(fmt.Sprintf("input schema: %s has type %q; use string, integer, number or boolean", where, kind))
	}
	if err := checkAnnotations(spec); err != nil {
		return err
	}
	if err := checkEnum(where, kind, spec); err != nil {
		return err
	}
	for _, bound := range []string{"minimum", "maximum"} {
		if _, set := spec[bound]; !set {
			continue
		}
		if kind != typeInteger && kind != typeNumber {
			return invalidSkill(fmt.Sprintf("input schema: %s: %s applies to numbers only", where, bound))
		}
		if _, err := numberKeyword(spec, bound); err != nil {
			return schemaError(where, err)
		}
	}
	if _, set := spec["minimum"]; set {
		if _, has := spec["maximum"]; has {
			low, _ := numberKeyword(spec, "minimum")
			high, _ := numberKeyword(spec, "maximum")
			if low > high {
				return invalidSkill(fmt.Sprintf("input schema: %s: minimum is above maximum", where))
			}
		}
	}
	if _, set := spec["maxLength"]; set {
		if kind != typeString {
			return invalidSkill(fmt.Sprintf("input schema: %s: maxLength applies to strings only", where))
		}
		if _, err := lengthKeyword(spec); err != nil {
			return schemaError(where, err)
		}
	}
	return nil
}

// checkEnum validates the enum of a property: a non-empty list of values of the property's type.
func checkEnum(where string, kind string, spec map[string]any) error {
	raw, set := spec["enum"]
	if !set {
		return nil
	}
	values, ok := raw.([]any)
	if !ok || len(values) == 0 {
		return invalidSkill(fmt.Sprintf("input schema: %s: enum must be a non-empty list", where))
	}
	for _, value := range values {
		if !matchesType(kind, value) {
			return invalidSkill(fmt.Sprintf("input schema: %s: enum value %v is not of type %s", where, value, kind))
		}
	}
	return nil
}

// checkAnnotations requires description and title, when present, to be strings. They are kept for the model and never
// change what is valid.
func checkAnnotations(node map[string]any) error {
	for _, key := range []string{"description", "title"} {
		if value, set := node[key]; set {
			if _, ok := value.(string); !ok {
				return invalidSkill(fmt.Sprintf("input schema: %s must be a string", key))
			}
		}
	}
	return nil
}

// checkAllowedKeys refuses any keyword outside the allowed set. This is the loud rejection: the schema is not partly
// enforced.
func checkAllowedKeys(node map[string]any, where string, allowed ...string) error {
	for key := range node {
		if !containsString(allowed, key) {
			return invalidSkill(fmt.Sprintf("input schema: %s: unsupported keyword %q", where, key))
		}
	}
	return nil
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// optionalObject returns the object under key, or nil when the key is absent.
func optionalObject(node map[string]any, key string) (map[string]any, error) {
	raw, set := node[key]
	if !set {
		return nil, nil
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidSkill(fmt.Sprintf("input schema: %s must be an object", key))
	}
	return object, nil
}

// optionalArray returns the array under key, or nil when the key is absent.
func optionalArray(node map[string]any, key string) ([]any, error) {
	raw, set := node[key]
	if !set {
		return nil, nil
	}
	array, ok := raw.([]any)
	if !ok {
		return nil, invalidSkill(fmt.Sprintf("input schema: %s must be a list", key))
	}
	return array, nil
}

// numberKeyword reads a numeric bound of a property schema.
func numberKeyword(spec map[string]any, key string) (float64, error) {
	number, ok := spec[key].(json.Number)
	if !ok {
		return 0, fmt.Errorf("%s must be a number", key)
	}
	value, err := number.Float64()
	if err != nil || math.IsInf(value, 0) {
		return 0, fmt.Errorf("%s is out of range", key)
	}
	return value, nil
}

// lengthKeyword reads maxLength: a non-negative whole number.
func lengthKeyword(spec map[string]any) (int, error) {
	number, ok := spec["maxLength"].(json.Number)
	if !ok {
		return 0, errors.New("maxLength must be a whole number")
	}
	value, err := number.Int64()
	if err != nil || value < 0 || value > math.MaxInt32 {
		return 0, errors.New("maxLength must be a whole number from 0 up")
	}
	return int(value), nil
}

// ValidateSkillInput checks the input a model sent against the input schema of a script skill. Empty input is an empty
// object. It fails with ErrInvalidSkillInput and names the first violation. It never runs anything.
func ValidateSkillInput(schema string, input []byte) error {
	if len(input) > maxSkillInputBytes {
		return fmt.Errorf("%w: input is too large, at most 64 KiB", berrors.ErrInvalidSkillInput)
	}
	if len(bytes.TrimSpace(input)) == 0 {
		input = []byte("{}")
	}
	root, err := decodeObject([]byte(schema))
	if err != nil {
		return fmt.Errorf("%w: the skill's input schema is unreadable: %w", berrors.ErrInvalidSkill, err)
	}
	object, err := decodeValue(input)
	if err != nil {
		return fmt.Errorf("%w: input is not valid JSON", berrors.ErrInvalidSkillInput)
	}
	fields, ok := object.(map[string]any)
	if !ok {
		return fmt.Errorf("%w: input must be a JSON object", berrors.ErrInvalidSkillInput)
	}
	properties, err := optionalObject(root, "properties")
	if err != nil {
		return fmt.Errorf("%w: %w", berrors.ErrInvalidSkill, err)
	}
	required, err := optionalArray(root, "required")
	if err != nil {
		return fmt.Errorf("%w: %w", berrors.ErrInvalidSkill, err)
	}
	for _, item := range required {
		name, _ := item.(string)
		if _, present := fields[name]; !present {
			return inputError("%q is required", name)
		}
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		spec, declared := properties[name].(map[string]any)
		if !declared {
			return inputError("%q is not a property of this skill", name)
		}
		if err := checkValue(name, spec, fields[name]); err != nil {
			return err
		}
	}
	return nil
}

// checkValue checks one value against the schema of its property.
func checkValue(name string, spec map[string]any, value any) error {
	kind, _ := spec["type"].(string)
	switch kind {
	case typeString:
		text, ok := value.(string)
		if !ok {
			return inputError("%q must be a string", name)
		}
		if _, set := spec["maxLength"]; set {
			limit, err := lengthKeyword(spec)
			if err != nil {
				return fmt.Errorf("%w: %w", berrors.ErrInvalidSkill, err)
			}
			if utf8.RuneCountInString(text) > limit {
				return inputError("%q must be at most %d characters", name, limit)
			}
		}
	case typeInteger:
		number, ok := value.(json.Number)
		if !ok || !isWholeNumber(number) {
			return inputError("%q must be an integer", name)
		}
	case typeNumber:
		if _, ok := value.(json.Number); !ok {
			return inputError("%q must be a number", name)
		}
	case typeBoolean:
		if _, ok := value.(bool); !ok {
			return inputError("%q must be a boolean", name)
		}
	}
	if err := checkBounds(name, spec, value); err != nil {
		return err
	}
	return checkEnumValue(name, spec, value)
}

// checkBounds checks minimum and maximum of a number.
func checkBounds(name string, spec map[string]any, value any) error {
	number, ok := value.(json.Number)
	if !ok {
		return nil
	}
	actual, err := number.Float64()
	if err != nil {
		return inputError("%q is out of range", name)
	}
	if _, set := spec["minimum"]; set {
		low, err := numberKeyword(spec, "minimum")
		if err != nil {
			return fmt.Errorf("%w: %w", berrors.ErrInvalidSkill, err)
		}
		if actual < low {
			return inputError("%q must be at least %s", name, formatBound(low))
		}
	}
	if _, set := spec["maximum"]; set {
		high, err := numberKeyword(spec, "maximum")
		if err != nil {
			return fmt.Errorf("%w: %w", berrors.ErrInvalidSkill, err)
		}
		if actual > high {
			return inputError("%q must be at most %s", name, formatBound(high))
		}
	}
	return nil
}

// checkEnumValue checks that a value is one of the enum values, when the property has an enum.
func checkEnumValue(name string, spec map[string]any, value any) error {
	raw, set := spec["enum"].([]any)
	if !set {
		return nil
	}
	for _, allowed := range raw {
		if equalJSON(allowed, value) {
			return nil
		}
	}
	listed, _ := json.Marshal(raw)
	return inputError("%q must be one of %s", name, listed)
}

// equalJSON compares two decoded JSON scalars.
func equalJSON(a any, b any) bool {
	switch left := a.(type) {
	case string:
		right, ok := b.(string)
		return ok && left == right
	case bool:
		right, ok := b.(bool)
		return ok && left == right
	case json.Number:
		right, ok := b.(json.Number)
		if !ok {
			return false
		}
		lf, lerr := left.Float64()
		rf, rerr := right.Float64()
		return lerr == nil && rerr == nil && lf == rf
	}
	return false
}

// matchesType reports whether a decoded JSON value has the schema type.
func matchesType(kind string, value any) bool {
	switch kind {
	case typeString:
		_, ok := value.(string)
		return ok
	case typeBoolean:
		_, ok := value.(bool)
		return ok
	case typeInteger:
		number, ok := value.(json.Number)
		return ok && isWholeNumber(number)
	case typeNumber:
		_, ok := value.(json.Number)
		return ok
	}
	return false
}

// isWholeNumber reports whether the JSON number has no fraction, so 3 and 3.0 are integers and 3.5 is not.
func isWholeNumber(number json.Number) bool {
	value, err := number.Float64()
	return err == nil && value == math.Trunc(value) && !math.IsInf(value, 0)
}

// formatBound renders a numeric bound the way the schema wrote it.
func formatBound(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// schemaError is a schema keyword this package cannot read, reported against the property that holds it.
func schemaError(where string, err error) error {
	return fmt.Errorf("%w: input schema: %s: %w", berrors.ErrInvalidSkill, where, err)
}

// inputError is a violation of the input schema, with the property name and the reason.
func inputError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidSkillInput, fmt.Sprintf(format, args...))
}

// decodeObject decodes JSON that must be exactly one object.
func decodeObject(data []byte) (map[string]any, error) {
	value, err := decodeValue(data)
	if err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("not a JSON object")
	}
	return object, nil
}

// decodeValue decodes exactly one JSON value, with numbers kept as text so integers are told apart from fractions.
func decodeValue(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode JSON: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after the JSON value")
	}
	return value, nil
}
