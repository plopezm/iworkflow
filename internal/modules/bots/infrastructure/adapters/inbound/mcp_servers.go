//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/bots/presentation/components"
	"iworkflow/internal/modules/bots/presentation/state"
)

// mountMCP registers the endpoints of the MCP servers tab of a bot. Every answer is the whole screen.
//
//	GET  /bots/bot/{id}/mcp/screen             the list
//	GET  /bots/bot/{id}/mcp/editor             the editor of a new server (?id= for a stored one)
//	POST /bots/bot/{id}/mcp/save               save the server; the form's id names a stored one
//	POST /bots/bot/{id}/mcp/{server}/delete    remove one server
//	POST /bots/bot/{id}/mcp/{server}/test      test the connection and list the tools
//	POST /bots/bot/{id}/mcp/{server}/reads     save the read marks, then test the server again
func (h *Handlers) mountMCP(r chi.Router) {
	r.Get("/bots/bot/{id}/mcp/screen", h.mcpScreenRoute)
	r.Get("/bots/bot/{id}/mcp/editor", h.mcpEditor)
	r.Post("/bots/bot/{id}/mcp/save", h.saveMCP)
	r.Post("/bots/bot/{id}/mcp/{server}/delete", h.deleteMCP)
	r.Post("/bots/bot/{id}/mcp/{server}/test", h.testMCP)
	r.Post("/bots/bot/{id}/mcp/{server}/reads", h.saveMCPReads)
}

// MCPPage is the MCP servers tab of one bot.
func (h *Handlers) MCPPage(ctx context.Context, botID string) templ.Component {
	return components.MCPServers(h.mcpScreen(ctx, botID, state.MCPScreen{}))
}

// MCPTabTitle is the title of the MCP servers tab of one bot.
func (h *Handlers) MCPTabTitle(ctx context.Context, botID string) string {
	return components.BotMCPTabTitle(ctx, h.botName(ctx, botID))
}

// mcpScreen loads the bot's name, whether its integrations toolset is on, and its servers without their secrets. A failure is
// shown and keeps the rest of the screen.
func (h *Handlers) mcpScreen(ctx context.Context, botID string, screen state.MCPScreen) state.MCPScreen {
	screen.BotID = botID
	bot, err := h.uc.GetBot.Execute(ctx, botID)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	} else {
		screen.BotName = bot.Name()
		screen.IntegrationsOff = !bot.Has(models.ToolIntegrations)
	}
	views, err := h.uc.ListMCPServers.Execute(ctx, botID)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
	}
	screen.Rows = make([]state.MCPRow, 0, len(views))
	for _, view := range views {
		screen.Rows = append(screen.Rows, mcpRow(view))
	}
	return screen
}

// mcpRow is the list view of a server. A local command is shown in full; a token and an environment value never are.
func mcpRow(view application.MCPServerView) state.MCPRow {
	row := state.MCPRow{
		ID: view.ID, Name: view.Name, Kind: string(view.Kind), Enabled: view.Enabled, URL: view.URL, AuthHeader: view.AuthHeader,
		HasToken: view.HasToken, EnvNames: view.EnvNames, ReadTools: view.ReadTools,
	}
	if view.Kind == models.MCPLocal {
		row.CommandLine = commandLine(view.Command, view.Args)
	}
	return row
}

// commandLine is a command and its arguments as one line, so the line shows exactly what runs. A word is quoted unless it is made
// only of plain characters: a space, a quote, a tab, a control character or an empty word would otherwise read as another line.
func commandLine(command string, args []string) string {
	parts := []string{quoteWord(command)}
	for _, arg := range args {
		parts = append(parts, quoteWord(arg))
	}
	return strings.Join(parts, " ")
}

// plainWord matches a word that reads the same quoted or not: no space, quote, backslash or control character.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:=@%+,-]+$`)

// quoteWord returns the word as it is when it is plain, and quoted otherwise.
func quoteWord(word string) string {
	if plainWord.MatchString(word) {
		return word
	}
	return strconv.Quote(word)
}

// mcpServerView finds a server of the bot by its id. A missing one is not an error.
func (h *Handlers) mcpServerView(ctx context.Context, botID string, id string) (application.MCPServerView, bool, error) {
	views, err := h.uc.ListMCPServers.Execute(ctx, botID)
	if err != nil {
		return application.MCPServerView{}, false, fmt.Errorf("find MCP server: %w", err)
	}
	for _, view := range views {
		if view.ID == id {
			return view, true, nil
		}
	}
	return application.MCPServerView{}, false, nil
}

// mcpSavedForm is the editor of a stored server. The token and the environment values are never copied into it: the env text
// has the names with no value, so a value is typed only to change it.
func mcpSavedForm(view application.MCPServerView) state.MCPForm {
	form := state.MCPForm{
		ID: view.ID, Name: view.Name, Kind: string(view.Kind), Enabled: view.Enabled, URL: view.URL, AuthHeader: view.AuthHeader,
		HasToken: view.HasToken, Command: view.Command, Args: strings.Join(view.Args, "\n"), ReadTools: view.ReadTools,
	}
	names := make([]string, 0, len(view.EnvNames))
	for _, name := range view.EnvNames {
		names = append(names, name+"=")
	}
	form.Env = strings.Join(names, "\n")
	if view.Kind == models.MCPLocal {
		form.StoredCommand = commandLine(view.Command, view.Args)
	}
	return form
}

// mcpNewForm is the editor of a new server: a remote one, enabled.
func mcpNewForm() state.MCPForm {
	return state.MCPForm{Kind: string(models.MCPRemote), Enabled: true}
}

// mcpScreenRoute answers the MCP servers list without its editor.
func (h *Handlers) mcpScreenRoute(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.MCPServers(h.mcpScreen(r.Context(), botID, state.MCPScreen{})))
}

// mcpEditor answers the list with the editor of a new server, or of a stored one.
func (h *Handlers) mcpEditor(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	ctx := r.Context()
	screen := h.mcpScreen(ctx, botID, state.MCPScreen{})
	id := r.URL.Query().Get("id")
	if id == "" {
		form := mcpNewForm()
		screen.Editor = &form
	} else {
		view, found, err := h.mcpServerView(ctx, botID, id)
		switch {
		case err != nil:
			screen.Failure = err.Error()
		case !found:
			screen.Failure = berrors.ErrMCPServerNotFound.Error()
		default:
			form := mcpSavedForm(view)
			screen.Editor = &form
		}
	}
	web.Render(w, r, http.StatusOK, components.MCPServers(screen))
}

// saveMCP adds a server, or edits the stored one the form names, and answers with the whole screen. A refused save keeps the editor
// open with what was typed; a stored token and environment value are never refilled.
func (h *Handlers) saveMCP(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	form, err := dto.DecodeMCPServerForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	input := form.Input(botID)
	var screen state.MCPScreen
	if input.ID == "" {
		_, err = h.uc.AddMCPServer.Execute(ctx, input)
	} else {
		_, err = h.uc.EditMCPServer.Execute(ctx, input)
	}
	if err != nil {
		editor := h.mcpEditorAfterFailure(ctx, botID, form)
		screen = state.MCPScreen{Editor: &editor, Failure: err.Error()}
	} else {
		screen = state.MCPScreen{Notice: state.NoticeMCPSaved}
	}
	web.Render(w, r, http.StatusOK, components.MCPServers(h.mcpScreen(ctx, botID, screen)))
}

// mcpEditorAfterFailure keeps the form the user sent. For a stored server it reports whether a token is stored, so the editor says
// so without showing it.
func (h *Handlers) mcpEditorAfterFailure(ctx context.Context, botID string, form dto.MCPServerForm) state.MCPForm {
	editor := state.MCPForm{
		ID: form.ID, Name: form.Name, Kind: form.Kind, Enabled: form.Enabled, URL: form.URL, AuthHeader: form.AuthHeader,
		ClearToken: form.ClearToken, Command: form.Command, Args: form.Args, Env: form.Env, ConfirmLocal: form.ConfirmLocal,
		ReadTools: form.ReadTools,
	}
	if form.ID != "" {
		if view, found, err := h.mcpServerView(ctx, botID, form.ID); err == nil && found {
			editor.HasToken = view.HasToken
			if view.Kind == models.MCPLocal {
				editor.StoredCommand = commandLine(view.Command, view.Args)
			}
		}
	}
	return editor
}

// deleteMCP removes one server and answers with the whole screen.
func (h *Handlers) deleteMCP(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	ctx := r.Context()
	var screen state.MCPScreen
	if err := h.uc.RemoveMCPServer.Execute(ctx, botID, chi.URLParam(r, "server")); err != nil {
		screen.Failure = err.Error()
	} else {
		screen.Notice = state.NoticeMCPRemoved
	}
	web.Render(w, r, http.StatusOK, components.MCPServers(h.mcpScreen(ctx, botID, screen)))
}

// testMCP tests one server and answers with the whole screen, its tools shown under its row.
func (h *Handlers) testMCP(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	ctx := r.Context()
	var screen state.MCPScreen
	h.mcpTest(ctx, botID, chi.URLParam(r, "server"), &screen)
	web.Render(w, r, http.StatusOK, components.MCPServers(h.mcpScreen(ctx, botID, screen)))
}

// saveMCPReads stores the read marks of one server, tests it again and answers with the whole screen. The marks are saved only
// when the form names the server's tools; a server that cannot be reached now still keeps them, with its cause shown.
func (h *Handlers) saveMCPReads(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	id := chi.URLParam(r, "server")
	readTools, err := dto.DecodeMCPReadTools(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var screen state.MCPScreen
	if _, err := h.uc.MarkMCPTools.Execute(ctx, botID, id, readTools); err != nil {
		screen.Failure = err.Error()
	} else {
		screen.Notice = state.NoticeMCPMarksSaved
		h.mcpTest(ctx, botID, id, &screen)
	}
	web.Render(w, r, http.StatusOK, components.MCPServers(h.mcpScreen(ctx, botID, screen)))
}

// mcpTest runs the test of one server into the screen: its tools with their access, or the scrubbed cause it could not be
// reached with.
func (h *Handlers) mcpTest(ctx context.Context, botID string, id string, screen *state.MCPScreen) {
	result, err := h.uc.TestMCPServer.Execute(ctx, botID, id)
	if err != nil {
		screen.Failure = firstFailure(screen.Failure, err)
		return
	}
	panel := state.MCPTestPanel{ServerID: id, Error: result.Error, Tools: make([]state.MCPToolRow, 0, len(result.Tools))}
	for _, tool := range result.Tools {
		panel.Tools = append(panel.Tools, state.MCPToolRow{
			Tool: tool.Tool, Action: tool.Action, Access: tool.Access, Description: tool.Description,
			Read: tool.Access == string(models.AccessRead),
		})
	}
	screen.Test = &panel
}
