package models_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// inputSchema is a schema that uses every supported keyword.
const inputSchema = `{
  "type": "object",
  "properties": {
    "city":   {"type": "string", "maxLength": 5, "description": "where"},
    "days":   {"type": "integer", "minimum": 1, "maximum": 7},
    "ratio":  {"type": "number", "minimum": 0.5},
    "metric": {"type": "boolean"},
    "unit":   {"type": "string", "enum": ["c", "f"]},
    "level":  {"type": "integer", "enum": [1, 2, 3]}
  },
  "required": ["city", "days"]
}`

func TestCheckSchemaAcceptsSupportedKeywords(t *testing.T) {
	require.NoError(t, models.CheckSkillSchema(inputSchema))
	require.NoError(t, models.CheckSkillSchema(`{"type":"object"}`), "a schema without properties takes no input")
}

func TestCheckSchemaRejectsWhatItCannotEnforce(t *testing.T) {
	cases := map[string]string{
		"top level not an object":    `{"type":"string"}`,
		"missing type":               `{"properties":{}}`,
		"unsupported top keyword":    `{"type":"object","oneOf":[]}`,
		"unsupported property type":  `{"type":"object","properties":{"x":{"type":"array"}}}`,
		"property without type":      `{"type":"object","properties":{"x":{"maxLength":3}}}`,
		"unsupported property key":   `{"type":"object","properties":{"x":{"type":"string","pattern":"a"}}}`,
		"min on a string":            `{"type":"object","properties":{"x":{"type":"string","minimum":1}}}`,
		"maxLength on an integer":    `{"type":"object","properties":{"x":{"type":"integer","maxLength":1}}}`,
		"minimum above maximum":      `{"type":"object","properties":{"x":{"type":"integer","minimum":5,"maximum":1}}}`,
		"negative maxLength":         `{"type":"object","properties":{"x":{"type":"string","maxLength":-1}}}`,
		"empty enum":                 `{"type":"object","properties":{"x":{"type":"string","enum":[]}}}`,
		"enum of the wrong type":     `{"type":"object","properties":{"x":{"type":"integer","enum":["one"]}}}`,
		"required of unknown prop":   `{"type":"object","properties":{"x":{"type":"string"}},"required":["y"]}`,
		"required not an array":      `{"type":"object","required":"x"}`,
		"properties not an object":   `{"type":"object","properties":[]}`,
		"property schema not object": `{"type":"object","properties":{"x":true}}`,
	}
	for name, schema := range cases {
		t.Run(name, func(t *testing.T) {
			err := models.CheckSkillSchema(schema)
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidSkill)
		})
	}
}

func TestValidateInputAcceptsConformingObjects(t *testing.T) {
	cases := []string{
		`{"city":"Oslo","days":3}`,
		`{"city":"Oslo","days":1,"ratio":0.5,"metric":true,"unit":"c","level":2}`,
		`{"city":"Ñandú","days":7}`, // maxLength counts characters, not bytes: 5 characters
		`  {"city" : "Rome", "days" : 2}  `,
	}
	for _, input := range cases {
		assert.NoError(t, models.ValidateSkillInput(inputSchema, []byte(input)), input)
	}
}

func TestValidateInputRejectsViolationsWithAClearReason(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"missing required", `{"city":"Oslo"}`, `"days" is required`},
		{"wrong type string", `{"city":3,"days":1}`, `"city" must be a string`},
		{"wrong type integer", `{"city":"Oslo","days":"1"}`, `"days" must be an integer`},
		{"fraction for integer", `{"city":"Oslo","days":1.5}`, `"days" must be an integer`},
		{"boolean as string", `{"city":"Oslo","days":1,"metric":"yes"}`, `"metric" must be a boolean`},
		{"below minimum", `{"city":"Oslo","days":0}`, `"days" must be at least 1`},
		{"above maximum", `{"city":"Oslo","days":8}`, `"days" must be at most 7`},
		{"too long", `{"city":"Oslo!!","days":1}`, `"city" must be at most 5 characters`},
		{"not in enum", `{"city":"Oslo","days":1,"unit":"k"}`, `"unit" must be one of`},
		{"enum number mismatch", `{"city":"Oslo","days":1,"level":4}`, `"level" must be one of`},
		{"undeclared property", `{"city":"Oslo","days":1,"extra":true}`, `"extra" is not a property`},
		{"array instead of object", `["Oslo"]`, "must be a JSON object"},
		{"null instead of object", `null`, "must be a JSON object"},
		{"not JSON", `{"city":`, "not valid JSON"},
		{"trailing data", `{"city":"Oslo","days":1} {}`, "not valid JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := models.ValidateSkillInput(inputSchema, []byte(tc.input))
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidSkillInput)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestValidateInputRefusesOversizedInput(t *testing.T) {
	input := `{"city":"Oslo","days":1,"pad":"` + strings.Repeat("p", 64<<10) + `"}`
	err := models.ValidateSkillInput(inputSchema, []byte(input))
	assert.ErrorIs(t, err, berrors.ErrInvalidSkillInput)
	assert.Contains(t, err.Error(), "too large")
}

func TestValidateInputEmptyMeansAnEmptyObject(t *testing.T) {
	assert.NoError(t, models.ValidateSkillInput(`{"type":"object"}`, nil))
	assert.ErrorIs(t, models.ValidateSkillInput(inputSchema, nil), berrors.ErrInvalidSkillInput, "city and days are required")
}
