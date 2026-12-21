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
	"strings"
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
		if _, err := exactKeyword(spec, bound); err != nil {
			return schemaError(where, err)
		}
	}
	if _, set := spec["minimum"]; set {
		if _, has := spec["maximum"]; has {
			low, err := exactKeyword(spec, "minimum")
			if err != nil {
				return schemaError(where, err)
			}
			high, err := exactKeyword(spec, "maximum")
			if err != nil {
				return schemaError(where, err)
			}
			if low.compare(high) > 0 {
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

// exactNumber is a JSON number as an exact decimal: a sign, its significant digits and a power of ten. It never rounds,
// so 9007199254740993 and 9007199254740992 stay different numbers, which a float64 would merge.
type exactNumber struct {
	negative bool
	// digits are the significant digits, with no leading or trailing zero. They are empty for zero.
	digits string
	// scale is the power of ten of the last digit: the value is digits * 10^scale.
	scale int64
}

// maxExponent bounds the exponent of a number the validator reads, so a huge exponent cannot make a comparison costly.
const maxExponent int64 = 1_000_000_000

// parseExactNumber reads the text of a JSON number as an exact decimal. It fails when the text is not a number or its
// exponent is beyond maxExponent.
func parseExactNumber(text string) (exactNumber, error) {
	var exponent int64
	if i := strings.IndexAny(text, "eE"); i >= 0 {
		parsed, err := strconv.ParseInt(text[i+1:], 10, 64)
		if err != nil || parsed > maxExponent || parsed < -maxExponent {
			return exactNumber{}, errors.New("the exponent is out of range")
		}
		exponent = parsed
		text = text[:i]
	}
	negative := strings.HasPrefix(text, "-")
	whole, fraction, hasFraction := strings.Cut(strings.TrimPrefix(text, "-"), ".")
	if !isDigits(whole) || (hasFraction && !isDigits(fraction)) {
		return exactNumber{}, errors.New("not a number")
	}
	trimmed := strings.TrimLeft(whole+fraction, "0")
	if trimmed == "" {
		return exactNumber{}, nil
	}
	significant := strings.TrimRight(trimmed, "0")
	return exactNumber{
		negative: negative,
		digits:   significant,
		scale:    exponent - int64(len(fraction)) + int64(len(trimmed)-len(significant)),
	}, nil
}

// exactKeyword reads a numeric keyword (minimum or maximum) of a property schema as an exact number.
func exactKeyword(spec map[string]any, key string) (exactNumber, error) {
	number, ok := spec[key].(json.Number)
	if !ok {
		return exactNumber{}, fmt.Errorf("%s must be a number", key)
	}
	value, err := parseExactNumber(number.String())
	if err != nil {
		return exactNumber{}, fmt.Errorf("%s is out of range: %w", key, err)
	}
	return value, nil
}

// sign is -1, 0 or +1 for a negative, zero or positive number.
func (n exactNumber) sign() int {
	switch {
	case n.digits == "":
		return 0
	case n.negative:
		return -1
	}
	return 1
}

// compare returns -1, 0 or +1 as n is below, equal to or above m.
func (n exactNumber) compare(m exactNumber) int {
	if n.sign() != m.sign() {
		if n.sign() < m.sign() {
			return -1
		}
		return 1
	}
	if n.sign() == 0 {
		return 0
	}
	magnitude := compareMagnitude(n, m)
	if n.negative {
		return -magnitude
	}
	return magnitude
}

// compareMagnitude compares |n| and |m|, both non-zero. The position of the leading digit decides first. At the same
// position the digits decide: neither ends in a zero, so a digit run that is a prefix of the other is the smaller.
func compareMagnitude(n exactNumber, m exactNumber) int {
	nTop := int64(len(n.digits)) + n.scale
	mTop := int64(len(m.digits)) + m.scale
	switch {
	case nTop < mTop:
		return -1
	case nTop > mTop:
		return 1
	}
	return strings.Compare(n.digits, m.digits)
}

// whole reports whether the number is an integer: no non-zero digit after the decimal point.
func (n exactNumber) whole() bool {
	return n.digits == "" || n.scale >= 0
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
	// A repeated key is refused before anything else: the script receives the raw bytes, and a decoder that keeps the last
	// value would judge a different input from the one the script reads.
	repeated, found, err := firstRepeatedKey(input)
	if err != nil {
		return fmt.Errorf("%w: input is not valid JSON", berrors.ErrInvalidSkillInput)
	}
	if found {
		return inputError("the key %q appears more than once", repeated)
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
	actual, err := parseExactNumber(number.String())
	if err != nil {
		return inputError("%q is out of range", name)
	}
	if _, set := spec["minimum"]; set {
		low, err := exactKeyword(spec, "minimum")
		if err != nil {
			return fmt.Errorf("%w: %w", berrors.ErrInvalidSkill, err)
		}
		if actual.compare(low) < 0 {
			return inputError("%q must be at least %s", name, spec["minimum"])
		}
	}
	if _, set := spec["maximum"]; set {
		high, err := exactKeyword(spec, "maximum")
		if err != nil {
			return fmt.Errorf("%w: %w", berrors.ErrInvalidSkill, err)
		}
		if actual.compare(high) > 0 {
			return inputError("%q must be at most %s", name, spec["maximum"])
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
		return ok && sameNumber(left, right)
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

// isWholeNumber reports whether the JSON number has no fraction, so 3 and 3.0 are integers and 3.5 is not. It compares
// the exact decimal, so 9007199254740993 is a whole number whatever a float64 would round it to.
func isWholeNumber(number json.Number) bool {
	value, err := parseExactNumber(number.String())
	return err == nil && value.whole()
}

// sameNumber reports whether two JSON numbers are the same exact value: 1 and 1.0 are, 9007199254740993 and
// 9007199254740992 are not.
func sameNumber(left json.Number, right json.Number) bool {
	l, lerr := parseExactNumber(left.String())
	r, rerr := parseExactNumber(right.String())
	return lerr == nil && rerr == nil && l.compare(r) == 0
}

// isDigits reports whether text is one or more ASCII digits.
func isDigits(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

// firstRepeatedKey returns the first key that appears twice in one object of data, at any depth, and whether there is
// one. Keys are compared after JSON unescaping, the way a JSON reader merges them. It fails when data is not JSON.
func firstRepeatedKey(data []byte) (string, bool, error) {
	return scanKeys(json.NewDecoder(bytes.NewReader(data)))
}

// scanKeys reads one JSON value token by token and reports its first repeated object key.
func scanKeys(decoder *json.Decoder) (string, bool, error) {
	token, err := decoder.Token()
	if err != nil {
		return "", false, fmt.Errorf("read JSON: %w", err)
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return "", false, nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for decoder.More() {
			keyToken, keyErr := decoder.Token()
			if keyErr != nil {
				return "", false, fmt.Errorf("read JSON key: %w", keyErr)
			}
			key, ok := keyToken.(string)
			if !ok {
				return "", false, errors.New("object key is not a string")
			}
			if seen[key] {
				return key, true, nil
			}
			seen[key] = true
			if repeated, found, valueErr := scanKeys(decoder); valueErr != nil || found {
				return repeated, found, valueErr
			}
		}
	case '[':
		for decoder.More() {
			if repeated, found, itemErr := scanKeys(decoder); itemErr != nil || found {
				return repeated, found, itemErr
			}
		}
	}
	// The closing delimiter of the object or array.
	if _, err := decoder.Token(); err != nil {
		return "", false, fmt.Errorf("read JSON: %w", err)
	}
	return "", false, nil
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
