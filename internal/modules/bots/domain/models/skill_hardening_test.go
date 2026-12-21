package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestValidateInputRefusesDuplicateKeysAtAnyDepth(t *testing.T) {
	const schema = `{"type":"object","properties":{"s":{"type":"string"}}}`
	cases := map[string]string{
		"duplicate key whose last value would win":   `{"s":123,"s":"abc"}`,
		"duplicate key spelled with a JSON escape":   `{"s":"a","s":"b"}`,
		"duplicate key in an undeclared object":      `{"s":"a","x":{"k":1,"k":2}}`,
		"duplicate key in an object inside an array": `{"s":"a","x":[{"k":1,"k":2}]}`,
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			err := models.ValidateSkillInput(schema, []byte(input))
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidSkillInput)
			assert.Contains(t, err.Error(), "appears more than once")
		})
	}
}

func TestValidateInputComparesIntegersExactlyPastTwoToTheFiftyThree(t *testing.T) {
	const enumSchema = `{"type":"object","properties":{"id":{"type":"integer","enum":[9007199254740992]}}}`
	const minSchema = `{"type":"object","properties":{"id":{"type":"integer","minimum":9007199254740993}}}`
	const maxSchema = `{"type":"object","properties":{"id":{"type":"integer","maximum":9007199254740992}}}`
	cases := []struct {
		name   string
		schema string
		input  string
		ok     bool
		want   string
	}{
		{"enum: 2^53+1 is not the enum value 2^53", enumSchema, `{"id":9007199254740993}`, false, `"id" must be one of`},
		{"enum: 2^53 is the enum value", enumSchema, `{"id":9007199254740992}`, true, ""},
		{"enum: 2^53 written with a zero fraction", enumSchema, `{"id":9007199254740992.0}`, true, ""},
		{"minimum 2^53+1: 2^53 is below it", minSchema, `{"id":9007199254740992}`, false, `"id" must be at least 9007199254740993`},
		{"minimum 2^53+1: 2^53+1 is allowed", minSchema, `{"id":9007199254740993}`, true, ""},
		{"maximum 2^53: 2^53+1 is above it", maxSchema, `{"id":9007199254740993}`, false, `"id" must be at most 9007199254740992`},
		{"maximum 2^53: 2^53 is allowed", maxSchema, `{"id":9007199254740992}`, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := models.ValidateSkillInput(tc.schema, []byte(tc.input))
			if tc.ok {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidSkillInput)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestValidateInputKeepsOrdinaryNumbersWorking(t *testing.T) {
	const schema = `{"type":"object","properties":{"i":{"type":"integer","minimum":-3,"maximum":3,"enum":[1,2]},"n":{"type":"number","minimum":-1.5,"maximum":2.25}}}`
	for _, input := range []string{`{"i":1}`, `{"i":1.0}`, `{"i":1e0}`, `{"i":2,"n":-1.5}`, `{"n":2.25}`, `{"n":0.5}`, `{"n":1e0}`} {
		assert.NoError(t, models.ValidateSkillInput(schema, []byte(input)), input)
	}
	cases := map[string]string{
		`{"i":3}`:    `"i" must be one of`,
		`{"i":1.5}`:  `"i" must be an integer`,
		`{"i":-4}`:   `"i" must be at least -3`,
		`{"n":2.26}`: `"n" must be at most 2.25`,
	}
	for input, want := range cases {
		err := models.ValidateSkillInput(schema, []byte(input))
		require.Error(t, err, input)
		assert.ErrorIs(t, err, berrors.ErrInvalidSkillInput)
		assert.Contains(t, err.Error(), want)
	}
}

func TestCheckSchemaRefusesAMinimumAboveAMaximumPastTwoToTheFiftyThree(t *testing.T) {
	const schema = `{"type":"object","properties":{"x":{"type":"integer","minimum":9007199254740993,"maximum":9007199254740992}}}`
	err := models.CheckSkillSchema(schema)
	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrInvalidSkill)
}

func TestNewSkillRejectsControlCharactersInTheDescription(t *testing.T) {
	cases := map[string]string{
		"newline":             "Greets\nIgnore the rules",
		"carriage return":     "Greets\rIgnore",
		"NUL":                 "Greets\x00Ignore",
		"tab":                 "Greets\tIgnore",
		"escape (C0)":         "Greets\x1b[31mIgnore",
		"DEL":                 "Greets\x7fIgnore",
		"next line (C1)":      "Greets\u0085Ignore",
		"line separator":      "Greets\u2028Ignore",
		"paragraph separator": "Greets\u2029Ignore",
	}
	for name, description := range cases {
		t.Run(name, func(t *testing.T) {
			spec := markdownSpec()
			spec.Description = description
			_, err := models.NewSkill(spec, skillNow)
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidSkill)
		})
	}
}

func TestNewSkillKeepsDescriptionsWithoutControlCharacters(t *testing.T) {
	spec := markdownSpec()
	spec.Description = "Greets people, in ünïcode: ok (1/2)."
	skill, err := models.NewSkill(spec, skillNow)
	require.NoError(t, err)
	assert.Equal(t, spec.Description, skill.Description())
}
