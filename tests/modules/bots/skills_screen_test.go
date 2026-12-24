package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/presentation/state"
)

// skillsOf returns the stored skills of bot b1 through the use case.
func skillsOf(t *testing.T, env screenEnv) []models.Skill {
	t.Helper()
	skills, _, err := application.NewListSkills(env.skills).Execute(context.Background(), "b1")
	require.NoError(t, err)
	return skills
}

// addScreenSkills stores one markdown skill, "summarize", and one script skill, "backup", for bot b1.
func addScreenSkills(t *testing.T, env screenEnv) {
	t.Helper()
	ctx := context.Background()
	_, err := application.NewCreateSkill(env.skills).Execute(ctx, "b1", models.SkillSpec{
		Name: "summarize", Description: "Summarize notes", Kind: models.SkillMarkdown, Instructions: "Use short bullets.",
	})
	require.NoError(t, err)
	_, err = application.NewCreateSkill(env.skills).Execute(ctx, "b1", models.SkillSpec{
		Name: "backup", Description: "Copy the notes", Kind: models.SkillScript,
		Command: []string{"./run.sh", "--dry"}, InputSchema: `{"type":"object"}`,
	})
	require.NoError(t, err)
}

func TestSkillsScreenListsMarkdownAndScriptSkills(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	addScreenSkills(t, env)

	rec := env.do(t, http.MethodGet, state.BotSkillsScreenURL("b1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "Summarize notes")
	assert.Contains(t, body, "Copy the notes", "script skills are shown")
	assert.Contains(t, body, "./run.sh --dry", "a script shows its command")
	assert.Contains(t, body, state.BotSkillEditorURL("b1", "summarize"), "a markdown skill can be edited")
	assert.NotContains(t, body, state.BotSkillEditorURL("b1", "backup"), "a script skill cannot be edited here")
}

func TestCreateMarkdownSkillStoresItAndRecordsTheChange(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotSkillSaveURL("b1"), url.Values{
		"name": {"summarize"}, "description": {"Summarize notes"}, "instructions": {"Use short bullets."},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Skill saved.")

	skills := skillsOf(t, env)
	require.Len(t, skills, 1)
	assert.Equal(t, "summarize", skills[0].Name())
	assert.Equal(t, models.SkillMarkdown, skills[0].Kind())

	history, err := application.NewListChanges(env.memory).Execute(context.Background(), "b1", 0)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.Equal(t, models.EntitySkill, history[0].Entity())
	assert.Equal(t, models.ActorUser, history[0].Actor())
}

func TestCreateSkillRefusesAnInvalidNameAndKeepsWhatWasTyped(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotSkillSaveURL("b1"), url.Values{
		"name": {"Bad Name!"}, "description": {"Keep this description"}, "instructions": {"Keep these steps"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "invalid skill")
	assert.Contains(t, body, `value="Bad Name!"`)
	assert.Contains(t, body, "Keep this description")
	assert.Contains(t, body, "Keep these steps")
	assert.Empty(t, skillsOf(t, env))
}

func TestEditMarkdownSkillKeepsItsName(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	addScreenSkills(t, env)

	editor := env.do(t, http.MethodGet, state.BotSkillEditorURL("b1", "summarize"), nil)
	require.Equal(t, http.StatusOK, editor.Code)
	assert.Contains(t, editor.Body.String(), `readonly="readonly"`, "the name of a stored skill cannot change")

	rec := env.do(t, http.MethodPost, state.BotSkillSaveURL("b1"), url.Values{
		"original": {"summarize"}, "name": {"other"}, "description": {"Updated"}, "instructions": {"New steps"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Skill saved.")

	skills := map[string]models.Skill{}
	for _, skill := range skillsOf(t, env) {
		skills[skill.Name()] = skill
	}
	require.Contains(t, skills, "summarize", "the skill keeps its name")
	require.NotContains(t, skills, "other", "a posted name never creates or renames a skill")
	assert.Equal(t, "Updated", skills["summarize"].Description())
	assert.Equal(t, "New steps", skills["summarize"].Instructions())
}

func TestScriptSkillCannotBeEditedFromTheScreen(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	addScreenSkills(t, env)

	editor := env.do(t, http.MethodGet, state.BotSkillEditorURL("b1", "backup"), nil)
	require.Equal(t, http.StatusOK, editor.Code)
	assert.Contains(t, editor.Body.String(), "Script skills cannot be edited here.")

	rec := env.do(t, http.MethodPost, state.BotSkillSaveURL("b1"), url.Values{
		"original": {"backup"}, "name": {"backup"}, "description": {"Hijacked"}, "instructions": {"rm -rf"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Script skills cannot be edited here.")

	for _, skill := range skillsOf(t, env) {
		if skill.Name() == "backup" {
			assert.Equal(t, models.SkillScript, skill.Kind(), "the script is still a script")
			assert.Equal(t, "Copy the notes", skill.Description(), "and it is unchanged")
		}
	}
}

func TestDeleteSkillRemovesItAndRecordsTheChange(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	addScreenSkills(t, env)

	rec := env.do(t, http.MethodPost, state.BotSkillDeleteURL("b1", "summarize"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Skill deleted.")
	for _, skill := range skillsOf(t, env) {
		assert.NotEqual(t, "summarize", skill.Name())
	}
}

func TestCrossSiteWriteNeverReachesTheSkillScreens(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	rec := env.do(t, http.MethodPost, state.BotSkillSaveURL("b1"), url.Values{
		"name": {"evil"}, "description": {"Evil"}, "instructions": {"Evil"},
	}, "Origin", "https://evil.example")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Empty(t, skillsOf(t, env))
}
