package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

const skillSchemaText = `{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`

// skillFixture is the memory fixture (bots "lex" at /work/lex and "vec" at /work/vec) plus the skill use cases.
type skillFixture struct {
	mem   memFixture
	paths *fakeScriptPaths
	deps  application.SkillDeps
}

func newSkillFixture(t *testing.T) skillFixture {
	t.Helper()
	mem := newMemFixture(t, 12)
	paths := &fakeScriptPaths{refuse: map[string]bool{"/etc/passwd": true}}
	return skillFixture{mem: mem, paths: paths, deps: application.SkillDeps{Memory: mem.deps, Paths: paths}}
}

func markdownInput(name string) models.SkillSpec {
	return models.SkillSpec{Name: name, Description: "Greets " + name, Kind: models.SkillMarkdown, Instructions: "Say hi."}
}

func scriptInput(name string, command ...string) models.SkillSpec {
	return models.SkillSpec{
		Name: name, Description: "Runs " + name, Kind: models.SkillScript,
		Command: command, InputSchema: skillSchemaText,
	}
}

func TestCreateSkillStoresAMarkdownSkillStampedByTheClock(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()

	skill, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", markdownInput("greet"))
	require.NoError(t, err)
	assert.Equal(t, "greet", skill.Name())
	assert.Equal(t, memNow, skill.UpdatedAt())
	assert.Empty(t, f.paths.checked, "a markdown skill names no path")

	got, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "greet")
	require.NoError(t, err)
	assert.Equal(t, skill, got)
}

func TestCreateSkillRefusesAnExistingNameAndKeepsTheOriginal(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	create := application.NewCreateSkill(f.deps)
	_, err := create.Execute(ctx, "lex", markdownInput("greet"))
	require.NoError(t, err)

	other := markdownInput("greet")
	other.Instructions = "Replaced."
	_, err = create.Execute(ctx, "lex", other)
	assert.ErrorIs(t, err, berrors.ErrSkillExists)

	got, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "greet")
	require.NoError(t, err)
	assert.Equal(t, "Say hi.", got.Instructions())
}

func TestInvalidSkillChangesNothingAndOpensNoFile(t *testing.T) {
	f := newSkillFixture(t)
	bad := markdownInput("greet")
	bad.Instructions = ""

	_, err := application.NewCreateSkill(f.deps).Execute(context.Background(), "lex", bad)
	assert.ErrorIs(t, err, berrors.ErrInvalidSkill)
	assert.Empty(t, f.mem.stores.opened, "validation runs before the bot's file is touched")
}

func TestCreateScriptSkillJudgesItsCommandAgainstTheBotDirectory(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()

	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", scriptInput("weather", "python3", "scripts/weather.py"))
	require.NoError(t, err)
	assert.Equal(t, []string{"/work/lex"}, f.paths.roots, "the check uses the bot's own directory")
	assert.Equal(t, [][]string{{"python3", "scripts/weather.py"}}, f.paths.checked)
}

func TestCreateScriptSkillRefusedWhenItsPathIsOutside(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()

	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", scriptInput("leak", "/etc/passwd"))
	assert.ErrorIs(t, err, berrors.ErrSkillPath)
	_, err = application.NewGetSkill(f.deps).Execute(ctx, "lex", "leak")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound, "a refused skill is not stored")
}

func TestUpdateSkillReplacesContentAndRestampsIt(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", markdownInput("greet"))
	require.NoError(t, err)

	f.mem.clock.at = memNow.Add(time.Hour)
	edited := markdownInput("greet")
	edited.Instructions = "Say hello, politely."
	updated, err := application.NewUpdateSkill(f.deps).Execute(ctx, "lex", edited)
	require.NoError(t, err)
	assert.Equal(t, "Say hello, politely.", updated.Instructions())
	assert.Equal(t, memNow.Add(time.Hour), updated.UpdatedAt())

	got, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "greet")
	require.NoError(t, err)
	assert.Equal(t, updated, got)
}

func TestUpdateSkillUnknownNameAndInvalidInputChangeNothing(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewUpdateSkill(f.deps).Execute(ctx, "lex", markdownInput("ghost"))
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound)

	_, err = application.NewCreateSkill(f.deps).Execute(ctx, "lex", markdownInput("greet"))
	require.NoError(t, err)
	bad := markdownInput("greet")
	bad.Description = ""
	_, err = application.NewUpdateSkill(f.deps).Execute(ctx, "lex", bad)
	assert.ErrorIs(t, err, berrors.ErrInvalidSkill)
	got, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "greet")
	require.NoError(t, err)
	assert.Equal(t, "Greets greet", got.Description())
}

func TestUpdateScriptSkillRefusedWhenItsPathIsOutside(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", scriptInput("weather", "python3", "w.py"))
	require.NoError(t, err)

	_, err = application.NewUpdateSkill(f.deps).Execute(ctx, "lex", scriptInput("weather", "/etc/passwd"))
	assert.ErrorIs(t, err, berrors.ErrSkillPath)
	got, err := application.NewGetSkill(f.deps).Execute(ctx, "lex", "weather")
	require.NoError(t, err)
	assert.Equal(t, []string{"python3", "w.py"}, got.Command(), "the stored command is unchanged")
}

func TestListSkillsReturnsTheBotsSkillsByName(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	create := application.NewCreateSkill(f.deps)
	for _, name := range []string{"zeta", "alpha"} {
		_, err := create.Execute(ctx, "lex", markdownInput(name))
		require.NoError(t, err)
	}
	list, _, err := application.NewListSkills(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "alpha", list[0].Name())
	assert.Equal(t, "zeta", list[1].Name())
}

func TestSkillsOfOneBotAreNeverVisibleToAnother(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", markdownInput("secret"))
	require.NoError(t, err)

	_, err = application.NewGetSkill(f.deps).Execute(ctx, "vec", "secret")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound)
	list, _, err := application.NewListSkills(f.deps).Execute(ctx, "vec")
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.ErrorIs(t, application.NewDeleteSkill(f.deps).Execute(ctx, "vec", "secret"), berrors.ErrSkillNotFound)

	// The same name is free in the other bot.
	_, err = application.NewCreateSkill(f.deps).Execute(ctx, "vec", markdownInput("secret"))
	assert.NoError(t, err)
}

func TestDeleteSkillRemovesItAndUnknownNamesFail(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", markdownInput("greet"))
	require.NoError(t, err)

	require.NoError(t, application.NewDeleteSkill(f.deps).Execute(ctx, "lex", "greet"))
	_, err = application.NewGetSkill(f.deps).Execute(ctx, "lex", "greet")
	assert.ErrorIs(t, err, berrors.ErrSkillNotFound)
	assert.ErrorIs(t, application.NewDeleteSkill(f.deps).Execute(ctx, "lex", "greet"), berrors.ErrSkillNotFound)
}

func TestSkillUseCasesReportAnUnknownBotAndStorageFailures(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "nobody", markdownInput("greet"))
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)

	f.mem.stores.stores["lex"] = newFakeMemoryStore()
	f.mem.stores.stores["lex"].failSkillWrite = berrors.ErrMemoryStorage
	_, err = application.NewCreateSkill(f.deps).Execute(ctx, "lex", markdownInput("greet"))
	assert.ErrorIs(t, err, berrors.ErrMemoryStorage)
}

func TestListSkillsReportsTheStoredRowsThatAreUnavailable(t *testing.T) {
	f := newSkillFixture(t)
	ctx := context.Background()
	_, err := application.NewCreateSkill(f.deps).Execute(ctx, "lex", markdownInput("greet"))
	require.NoError(t, err)
	f.mem.stores.stores["lex"].unavailable = []string{"broken"}

	list, unavailable, err := application.NewListSkills(f.deps).Execute(ctx, "lex")
	require.NoError(t, err)
	require.Len(t, list, 1, "the valid skill is still listed")
	assert.Equal(t, []string{"broken"}, unavailable)
}
