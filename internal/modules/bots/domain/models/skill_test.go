package models_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

var skillNow = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

const validSchema = `{"type":"object","properties":{"city":{"type":"string","maxLength":20}},"required":["city"]}`

func markdownSpec() models.SkillSpec {
	return models.SkillSpec{Name: "greet", Description: "Greets people", Kind: models.SkillMarkdown, Instructions: "Say hello."}
}

func scriptSpec() models.SkillSpec {
	return models.SkillSpec{
		Name: "weather", Description: "Looks up the weather", Kind: models.SkillScript,
		Command: []string{"python3", "scripts/weather.py"}, InputSchema: validSchema,
	}
}

func TestNewSkillAcceptsValidMarkdownAndScriptSkills(t *testing.T) {
	md, err := models.NewSkill(markdownSpec(), skillNow)
	require.NoError(t, err)
	assert.Equal(t, "greet", md.Name())
	assert.Equal(t, models.SkillMarkdown, md.Kind())
	assert.Equal(t, "Say hello.", md.Instructions())
	assert.Equal(t, skillNow, md.UpdatedAt())
	assert.Zero(t, md.Timeout(), "a markdown skill has no timeout")

	sc, err := models.NewSkill(scriptSpec(), skillNow)
	require.NoError(t, err)
	assert.Equal(t, models.SkillScript, sc.Kind())
	assert.Equal(t, []string{"python3", "scripts/weather.py"}, sc.Command())
	assert.Equal(t, models.DefaultSkillTimeout, sc.Timeout(), "a zero timeout means the default")
}

func TestNewSkillReturnsCopiesOfItsCommand(t *testing.T) {
	sc, err := models.NewSkill(scriptSpec(), skillNow)
	require.NoError(t, err)
	sc.Command()[0] = "rm"
	assert.Equal(t, "python3", sc.Command()[0])
}

func TestNewSkillRejectsInvalidSkills(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(s *models.SkillSpec)
		want   string
	}{
		{"empty name", func(s *models.SkillSpec) { s.Name = "" }, "name"},
		{"upper case name", func(s *models.SkillSpec) { s.Name = "Greet" }, "name"},
		{"name starts with dash", func(s *models.SkillSpec) { s.Name = "-greet" }, "name"},
		{"name with a dot", func(s *models.SkillSpec) { s.Name = "gr.eet" }, "name"},
		{"name too long", func(s *models.SkillSpec) { s.Name = strings.Repeat("a", 49) }, "name"},
		{"empty description", func(s *models.SkillSpec) { s.Description = "  " }, "description"},
		{"description too long", func(s *models.SkillSpec) { s.Description = strings.Repeat("d", 201) }, "description"},
		{"unknown kind", func(s *models.SkillSpec) { s.Kind = "binary" }, "kind"},
		{"markdown without instructions", func(s *models.SkillSpec) { s.Instructions = " \n" }, "instructions"},
		{"markdown instructions too big", func(s *models.SkillSpec) { s.Instructions = strings.Repeat("x", 32<<10+1) }, "instructions"},
		{"markdown with a command", func(s *models.SkillSpec) { s.Command = []string{"sh", "x.sh"} }, "command"},
		{"script with instructions", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Instructions = "text"
		}, "instructions"},
		{"script without command", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Command = nil
		}, "command"},
		{"script with 33 arguments", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Command = make([]string, 33)
			s.Command[0] = "sh"
			for i := 1; i < 33; i++ {
				s.Command[i] = "a"
			}
		}, "command"},
		{"script with an empty argv0", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Command = []string{"", "x.py"}
		}, "command"},
		{"script argument with NUL", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Command = []string{"python3", "a\x00b.py"}
		}, "command"},
		{"bare command outside the allowlist", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Command = []string{"curl", "https://example.com"}
		}, "allowlist"},
		{"timeout negative", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Timeout = -time.Second
		}, "timeout"},
		{"timeout above ten minutes", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Timeout = 10*time.Minute + time.Second
		}, "timeout"},
		{"timeout not whole seconds", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.Timeout = 1500 * time.Millisecond
		}, "timeout"},
		{"timeout on a markdown skill", func(s *models.SkillSpec) { s.Timeout = time.Second }, "timeout"},
		{"script without schema", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.InputSchema = ""
		}, "schema"},
		{"schema is not JSON", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.InputSchema = `{"type":`
		}, "schema"},
		{"schema is a JSON array", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.InputSchema = `[]`
		}, "schema"},
		{"schema too big", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.InputSchema = `{"type":"object","description":"` + strings.Repeat("d", 16<<10) + `"}`
		}, "schema"},
		{"schema with an unsupported keyword", func(s *models.SkillSpec) {
			*s = scriptSpec()
			s.InputSchema = `{"type":"object","allOf":[]}`
		}, "schema"},
		{"markdown with a schema", func(s *models.SkillSpec) { s.InputSchema = validSchema }, "schema"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := markdownSpec()
			tc.mutate(&spec)
			_, err := models.NewSkill(spec, skillNow)
			require.Error(t, err)
			assert.ErrorIs(t, err, berrors.ErrInvalidSkill)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestNewSkillRefusesNamesOfBuiltInTools(t *testing.T) {
	for _, name := range []string{"bash", "read", "write", "edit", "memory", "memory_save", "memory_search", "session_search",
		"web_search", "web_fetch", "skills_list", "skill_view", "skill_run", "skill_manage", "cronjob_manage",
		"notify", "http_request"} {
		spec := markdownSpec()
		spec.Name = name
		_, err := models.NewSkill(spec, skillNow)
		assert.ErrorIs(t, err, berrors.ErrInvalidSkill, name)
	}
}

func TestNewSkillAcceptsTheNameLimits(t *testing.T) {
	spec := markdownSpec()
	spec.Name = "a" + strings.Repeat("9", 47) // 48 characters, the longest name
	_, err := models.NewSkill(spec, skillNow)
	assert.NoError(t, err)
	spec.Name = "0"
	_, err = models.NewSkill(spec, skillNow)
	assert.NoError(t, err)
}

func TestNewSkillTrimsTheDescriptionAndAcceptsTheLimits(t *testing.T) {
	spec := markdownSpec()
	spec.Description = "  " + strings.Repeat("é", 200) + "  "
	skill, err := models.NewSkill(spec, skillNow)
	require.NoError(t, err)
	assert.Len(t, []rune(skill.Description()), 200)
}

func TestNewSkillKeepsAnExplicitTimeout(t *testing.T) {
	spec := scriptSpec()
	spec.Timeout = 10 * time.Minute
	skill, err := models.NewSkill(spec, skillNow)
	require.NoError(t, err)
	assert.Equal(t, 10*time.Minute, skill.Timeout())
}
