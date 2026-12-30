package components

import (
	"bytes"
	"context"
	"iworkflow/internal/core/folderpicker"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/workspaces/presentation/state"
)

// render renders a component in Spanish, the language the e2e scripts run in.
func render(t *testing.T, component templ.Component) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})
	var buffer bytes.Buffer
	require.NoError(t, component.Render(ctx, &buffer))
	return buffer.String()
}

func TestEmptyTableSaysThereAreNoWorkspaces(t *testing.T) {
	body := render(t, WorkspaceTable(state.TableView{}))

	assert.Contains(t, body, "Aún no hay workspaces registrados.")
	assert.NotContains(t, body, "<article", "no card is rendered without rows")
}

func TestTableRowEscapesTheNameAndLinksTheTabs(t *testing.T) {
	body := render(t, WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{{
		ID: "w1", Name: `<script>alert(1)</script>`, Path: "/repos/a", BaseBranch: "main",
		EditHref: "/workspaces/w1/edit", TerminalHref: "/workspaces/w1/terminal",
	}}}))

	assert.NotContains(t, body, "<script>alert(1)</script>")
	assert.Contains(t, body, "&lt;script&gt;")
	assert.Contains(t, body, `href="/workspaces/w1/edit"`)
	assert.Contains(t, body, `hx-post="/workspaces/w1/delete"`)
	assert.Contains(t, body, "¿Quitar el workspace &#34;&lt;script&gt;")
}

func TestTableIsSwappedOutOfBandOnlyWhenAskedTo(t *testing.T) {
	inPlace := render(t, WorkspaceTable(state.TableView{}))
	outOfBand := render(t, WorkspaceTable(state.TableView{OutOfBand: true}))

	assert.NotContains(t, inPlace, "hx-swap-oob")
	assert.Contains(t, outOfBand, `hx-swap-oob="true"`)
}

func TestTableShowsTheErrorOfTheLastAttempt(t *testing.T) {
	body := render(t, WorkspaceTable(state.TableView{Error: "el workspace tiene tareas activas"}))

	assert.Contains(t, body, "el workspace tiene tareas activas")
}

func TestPromptNamesTheReasonAndItsConfirmLabel(t *testing.T) {
	cases := map[string]struct {
		reason  string
		message string
		label   string
	}{
		"missing folder":   {state.ReasonMissingFolder, "La carpeta /repos/x no existe.", "Crear e inicializar"},
		"not a repository": {state.ReasonNotAGitRepo, "/repos/x no es un repositorio git.", "Inicializar"},
		"no commits":       {state.ReasonNoCommits, "El repositorio /repos/x no tiene commits.", "Crear commit"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			prompt := state.InitializationPrompt{Path: "/repos/x", Reason: tc.reason}

			body := render(t, registerPrompt(prompt))

			assert.Contains(t, body, tc.message)
			assert.Contains(t, body, tc.label)
		})
	}
}

func TestClosedPickerIsAnEmptyContainer(t *testing.T) {
	body := render(t, DirectoryPicker(folderpicker.View{}))

	assert.Equal(t, `<div id="workspace-picker"></div>`, strings.TrimSpace(body))
}

func TestPickerWithoutEntriesSaysNoSubfolders(t *testing.T) {
	body := render(t, DirectoryPicker(folderpicker.View{Open: true, Path: "/repos"}))

	assert.Contains(t, body, `id="modal-panel"`)
	assert.Contains(t, body, "Sin subcarpetas")
	assert.Contains(t, body, `disabled`, "the up button is disabled without a parent")
}

func TestPickerEntriesMarkGitRepositories(t *testing.T) {
	body := render(t, folderpicker.PickerEntries(folderpicker.View{Entries: []folderpicker.Entry{
		{Name: "repo", Path: "/repos/repo", IsGitRepo: true},
		{Name: "plain", Path: "/repos/plain"},
	}}, FolderTarget))

	assert.Contains(t, body, ">git</span>")
	assert.Equal(t, 1, strings.Count(body, ">git</span>"), "only the repository carries the badge")
}

// memoryRow renders one workspace row carrying the given Engram chip.
func memoryRow(t *testing.T, chip state.MemoryChip) string {
	t.Helper()
	return render(t, WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{{
		ID: "w1", Name: "alpha", Path: "/repos/alpha", BaseBranch: "main",
		EditHref: "/workspaces/w1/edit", TerminalHref: "/workspaces/w1/terminal",
		Memory: chip,
	}}}))
}

func TestMemoryChipSaysHowManyMemoriesTheWorkspaceHas(t *testing.T) {
	many := memoryRow(t, state.MemoryChip{State: state.MemoryChipAvailable, Count: 3})
	one := memoryRow(t, state.MemoryChip{State: state.MemoryChipAvailable, Count: 1})

	assert.Contains(t, many, "Engram · 3 memorias")
	assert.Contains(t, one, "Engram · 1 memoria", "one memory is singular")
	assert.NotContains(t, one, "1 memorias")
	assert.NotContains(t, many, "memory-chip-off", "an available chip keeps the accent tint")
}

func TestMemoryChipSaysThereAreNoMemoriesYetWhenEngramAnswersEmpty(t *testing.T) {
	body := memoryRow(t, state.MemoryChip{State: state.MemoryChipEmpty})

	assert.Contains(t, body, "Engram · sin memorias")
	assert.NotContains(t, body, "memory-chip-off")
}

func TestMemoryChipIsMutedWhenEngramIsUnavailable(t *testing.T) {
	body := memoryRow(t, state.MemoryChip{State: state.MemoryChipUnavailable})

	assert.Contains(t, body, "Engram no disponible")
	assert.Contains(t, body, `class="memory-chip memory-chip-off"`)
	assert.NotContains(t, body, "text-error", "unavailable is a normal state, not an error style")
}

func TestMemoryChipIsAbsentWhenNoProviderIsWired(t *testing.T) {
	body := memoryRow(t, state.MemoryChip{State: state.MemoryChipHidden})

	assert.Contains(t, body, "alpha", "the row is still listed")
	assert.NotContains(t, body, "memory-chip", "no chip at all, not even a muted one")
	assert.NotContains(t, body, "Engram")
}

func TestMemoryChipHasNoLastActivityTitle(t *testing.T) {
	body := memoryRow(t, state.MemoryChip{State: state.MemoryChipAvailable, Count: 2})

	assert.NotContains(t, body, "Última actividad", "the chip shows no last activity: Engram does not expose it")
}

func TestMemoryChipTextsExistInEveryLanguage(t *testing.T) {
	cases := map[string]state.MemoryChip{
		"many":        {State: state.MemoryChipAvailable, Count: 4},
		"one":         {State: state.MemoryChipAvailable, Count: 1},
		"empty":       {State: state.MemoryChipEmpty},
		"unavailable": {State: state.MemoryChipUnavailable},
	}
	for _, locale := range []i18n.Locale{i18n.En, i18n.Zh, i18n.De, i18n.Fr} {
		ctx := i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
		for name, chip := range cases {
			text := memoryChipText(ctx, chip)
			assert.NotEmpty(t, text, "%s in %s", name, locale)
			assert.Contains(t, text, "Engram", "%s in %s", name, locale)
			if locale != i18n.En {
				assert.NotEqual(t, memoryChipText(i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true}), chip), text,
					"%s is translated in %s", name, locale)
			}
		}
	}
}

func TestTableRowLinksTheMemoriesPage(t *testing.T) {
	body := render(t, WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{{
		ID: "w1", Name: "a", Path: "/repos/a", MemoriesHref: "/workspaces/w1/memories",
	}}}))

	assert.Contains(t, body, `href="/workspaces/w1/memories"`)
	assert.Contains(t, body, "Memorias")
}

func TestTableRowLinksTheFileExplorer(t *testing.T) {
	body := render(t, WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{{
		ID: "w1", Name: "a", Path: "/repos/a", FilesHref: "/workspaces/w1",
	}}}))

	assert.Contains(t, body, `href="/workspaces/w1"`)
	assert.Contains(t, body, "Archivos")
}

func TestTableRowShowsItsGroupOnlyWhenItHasOne(t *testing.T) {
	grouped := render(t, WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{{ID: "w1", Name: "alpha", GroupName: "Family", GroupColor: "teal", SectionStart: true}}}))
	ungrouped := render(t, WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{{ID: "w2", Name: "beta"}}}))

	assert.Contains(t, grouped, "data-workspace-group")
	assert.Contains(t, grouped, "Family")
	assert.NotContains(t, ungrouped, "data-workspace-group")
}

func TestTableHeadsTheUngroupedSectionWhenThereAreGroups(t *testing.T) {
	body := render(t, WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{
		{ID: "w1", Name: "alpha", GroupName: "Family", SectionStart: true},
		{ID: "w2", Name: "beta", SectionStart: true},
	}}))

	assert.Equal(t, 2, strings.Count(body, "data-workspace-group"))
	assert.Contains(t, body, "Sin grupo")
}

func TestTableRefreshesItselfWithAMorph(t *testing.T) {
	body := render(t, WorkspaceTable(state.TableView{}))

	assert.Contains(t, body, `hx-get="/workspaces/table"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, body, `hx-sync="this:replace"`)
	assert.Contains(t, body, `sse:changed`)

	fragment := render(t, WorkspaceTableBody(state.TableView{}))
	assert.NotContains(t, fragment, `id="workspace-table"`, "the refresh answers the content, not the listening element")
}

func TestTableRowLinksTheBranchesTabBetweenTerminalAndRemove(t *testing.T) {
	body := render(t, WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{{
		ID: "w1", Name: "a", Path: "/repos/a", TerminalHref: "/workspaces/w1/terminal", BranchesHref: "/workspaces/w1/branches",
	}}}))

	assert.Contains(t, body, `href="/workspaces/w1/branches"`)
	assert.Contains(t, body, "Ramas")
	terminal := strings.Index(body, `href="/workspaces/w1/terminal"`)
	branches := strings.Index(body, `href="/workspaces/w1/branches"`)
	remove := strings.Index(body, "Quitar")
	assert.Less(t, terminal, branches, "the branches button follows Abrir terminal")
	assert.Less(t, branches, remove, "the branches button comes before Quitar")
}

func TestTableBranchesButtonIsTranslated(t *testing.T) {
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})
	var buffer bytes.Buffer
	component := WorkspaceTable(state.TableView{Rows: []state.WorkspaceRow{{
		ID: "w1", Name: "a", Path: "/repos/a", BranchesHref: "/workspaces/w1/branches",
	}}})
	require.NoError(t, component.Render(ctx, &buffer))

	assert.Contains(t, buffer.String(), "Branches")
	assert.NotContains(t, buffer.String(), "Ramas")
}
