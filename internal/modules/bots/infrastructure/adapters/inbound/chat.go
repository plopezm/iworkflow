//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"net/http"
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

// chatTitleRunes is how much of a conversation's first message names it in the list.
const chatTitleRunes = 60

// mountChat registers the endpoints of the chat tab of a bot. Every answer is the whole screen, except the log, which answers
// with its own element.
//
//	GET  /bots/bot/{id}/chat/screen?session=          the conversations and the open one (none is a new conversation)
//	GET  /bots/bot/{id}/chat/live?session=            the log of the open conversation, polled while an answer runs
//	GET  /bots/bot/{id}/chat/sessions?session=        the list of conversations, polled while an answer runs in any
//	POST /bots/bot/{id}/chat/send                     send a message; an empty session_id starts a conversation
//	POST /bots/bot/{id}/chat/{session}/stop           ask the answer of a conversation to stop: the log and the status answer
func (h *Handlers) mountChat(r chi.Router) {
	r.Get("/bots/bot/{id}/chat/screen", h.chatScreenRoute)
	r.Get("/bots/bot/{id}/chat/live", h.chatLive)
	r.Get("/bots/bot/{id}/chat/sessions", h.chatSessionsRoute)
	r.Post("/bots/bot/{id}/chat/send", h.sendChat)
	r.Post("/bots/bot/{id}/chat/{session}/stop", h.stopChat)
}

// ChatPage is the chat tab of one bot, with the conversation sessionID open, or a new one when it is empty.
func (h *Handlers) ChatPage(ctx context.Context, botID string, sessionID string) templ.Component {
	return components.Chat(h.chatScreen(ctx, botID, sessionID, state.ChatScreen{}))
}

// ChatTabTitle is the title of the chat tab of one bot.
func (h *Handlers) ChatTabTitle(ctx context.Context, botID string) string {
	return components.BotChatTabTitle(ctx, h.botName(ctx, botID))
}

// chatScreenRoute answers the chat screen with the conversation named in the query, or a new one.
func (h *Handlers) chatScreenRoute(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.Chat(h.chatScreen(r.Context(), botID, r.URL.Query().Get("session"), state.ChatScreen{})))
}

// chatScreen loads the whole chat screen: the bot, its conversations, the open one and the permissions waiting for the user.
// A failure to read one part is shown and keeps the rest; a missing bot is shown as missing.
func (h *Handlers) chatScreen(ctx context.Context, botID string, sessionID string, screen state.ChatScreen) state.ChatScreen {
	screen.BotID = botID
	bot, err := h.uc.GetBot.Execute(ctx, botID)
	switch {
	case err == nil:
		screen.BotName = bot.Name()
		screen.BotPaused = bot.Paused()
	case botGone(err):
		screen.Missing = true
		return screen
	default:
		screen.Failure = firstFailure(screen.Failure, err)
	}
	screen = h.withSessions(ctx, botID, sessionID, screen)
	screen = h.openConversation(ctx, botID, sessionID, screen)
	return h.withPending(ctx, botID, screen)
}

// withSessions loads the list of conversations, newest first, with the open one marked and the ones with an answer in
// progress. A failure to read the list is shown in its place.
func (h *Handlers) withSessions(ctx context.Context, botID string, sessionID string, screen state.ChatScreen) state.ChatScreen {
	sessions, err := h.uc.Chats.Sessions(ctx, botID)
	if err != nil {
		screen.SessionsFailure = err.Error()
	}
	screen.Sessions = make([]state.ChatSessionRow, 0, len(sessions))
	for _, summary := range sessions {
		id := summary.Session().ID()
		row := state.ChatSessionRow{
			ID:      id,
			Title:   chatTitleOf(summary.FirstUser()),
			Started: stamp(summary.Session().CreatedAt()),
			Active:  id == sessionID,
			Running: h.uc.Chats.Running(botID, id),
		}
		screen.Sessions = append(screen.Sessions, row)
		if row.Active {
			screen.SessionTitle = row.Title
		}
	}
	return screen
}

// chatSessionsRoute answers the list of conversations alone. The page polls it while an answer runs, and morphs the list.
func (h *Handlers) chatSessionsRoute(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	sessionID := r.URL.Query().Get("session")
	screen := h.withSessions(r.Context(), botID, sessionID, state.ChatScreen{BotID: botID, SessionID: sessionID})
	web.Render(w, r, http.StatusOK, components.ChatSessions(screen))
}

// withPending counts the permission requests of the bot that wait for the user. The log counts them on every poll, so a
// request that appears during an answer shows at once.
func (h *Handlers) withPending(ctx context.Context, botID string, screen state.ChatScreen) state.ChatScreen {
	pending, err := h.uc.Chats.PendingPermissions(ctx, botID)
	if err != nil {
		screen.PendingFailure = err.Error()
	}
	screen.Pending = len(pending)
	return screen
}

// openConversation loads the log of the open conversation. A conversation that does not exist, or is a scheduled run, is
// reported and the screen shows a new one instead.
func (h *Handlers) openConversation(ctx context.Context, botID string, sessionID string, screen state.ChatScreen) state.ChatScreen {
	screen.SessionID = sessionID
	if sessionID == "" {
		return screen
	}
	screen.Running = h.uc.Chats.Running(botID, sessionID)
	screen.Stopping = h.uc.Chats.Stopping(botID, sessionID)
	conversation, err := h.uc.Chats.Transcript(ctx, botID, sessionID)
	switch {
	case errors.Is(err, berrors.ErrSessionNotFound):
		screen.SessionID = ""
		screen.SessionTitle = ""
		screen.Running = false
		screen.Stopping = false
		if screen.Problem == state.ProblemNone {
			screen.Problem = state.ProblemSessionMissing
		}
	case err != nil:
		screen.MessagesFailure = err.Error()
	default:
		screen.Messages = chatRows(conversation.Messages)
		screen.Limited = conversation.Limited
	}
	return screen
}

// chatLive answers the log of the open conversation. The page polls it and morphs the log with the answer.
func (h *Handlers) chatLive(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	web.Render(w, r, http.StatusOK, components.ChatLive(h.chatLiveScreen(r.Context(), botID, r.URL.Query().Get("session"))))
}

// chatLiveScreen loads what the log shows: the bot's name, the open conversation and the permissions waiting for the user.
func (h *Handlers) chatLiveScreen(ctx context.Context, botID string, sessionID string) state.ChatScreen {
	screen := state.ChatScreen{BotID: botID}
	if bot, err := h.uc.GetBot.Execute(ctx, botID); err == nil {
		screen.BotName = bot.Name()
	}
	screen = h.openConversation(ctx, botID, sessionID, screen)
	return h.withPending(ctx, botID, screen)
}

// sendChat records the message and starts its answer, then answers the whole screen. A refused message is kept in the composer
// with the reason, so nothing the user typed is lost.
func (h *Handlers) sendChat(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	form, err := dto.DecodeChatForm(r)
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	sessionID, sendErr := h.uc.Chats.Send(ctx, botID, form.SessionID, form.Message)
	var screen state.ChatScreen
	if sendErr != nil {
		screen.Problem, screen.Failure = chatRefusal(sendErr)
		screen.Draft = form.Message
		sessionID = form.SessionID
	}
	web.Render(w, r, http.StatusOK, components.Chat(h.chatScreen(ctx, botID, sessionID, screen)))
}

// stopChat asks the answer of a conversation to stop. The answer ends a moment later, and records that it was stopped. The
// response is the log, which shows the answer as stopping, and the status out of band: it never replaces the composer, so a
// draft typed while the stop is on its way is kept.
func (h *Handlers) stopChat(w http.ResponseWriter, r *http.Request) {
	botID := chi.URLParam(r, "id")
	sessionID := chi.URLParam(r, "session")
	ctx := r.Context()
	var problem state.Problem
	var failure string
	if err := h.uc.Chats.Stop(ctx, botID, sessionID); err != nil {
		problem, failure = chatRefusal(err)
	}
	screen := h.chatLiveScreen(ctx, botID, sessionID)
	screen.Problem, screen.Failure = problem, failure
	web.Render(w, r, http.StatusOK, components.ChatStopOutcome(screen))
}

// chatRefusal names the refusals the chat explains itself. Any other error is shown as the use case reports it.
func chatRefusal(err error) (state.Problem, string) {
	switch {
	case errors.Is(err, berrors.ErrEmptyMessage):
		return state.ProblemEmptyMessage, ""
	case errors.Is(err, berrors.ErrTurnInProgress):
		return state.ProblemTurnInProgress, ""
	case errors.Is(err, berrors.ErrTurnNotRunning):
		return state.ProblemNothingToStop, ""
	case errors.Is(err, berrors.ErrChatStopped):
		return state.ProblemChatStopped, ""
	case errors.Is(err, berrors.ErrBotPaused):
		return state.ProblemBotPaused, ""
	case errors.Is(err, berrors.ErrSessionNotFound):
		return state.ProblemSessionMissing, ""
	case botGone(err):
		return state.ProblemBotNotFound, ""
	}
	return state.ProblemNone, err.Error()
}

// chatRows maps the stored messages to the rows of the log. A system message that is not a note is left out.
func chatRows(messages []models.Message) []state.ChatMessageRow {
	rows := make([]state.ChatMessageRow, 0, len(messages))
	for _, message := range messages {
		switch message.Role() {
		case models.RoleUser:
			rows = append(rows, state.ChatMessageRow{Role: state.ChatRoleUser, Text: message.Content()})
		case models.RoleAssistant:
			rows = append(rows, state.ChatMessageRow{Role: state.ChatRoleAssistant, Text: message.Content()})
		case models.RoleTool:
			name, status, _ := application.ParseToolOutput(message.Content())
			rows = append(rows, state.ChatMessageRow{Role: state.ChatRoleTool, Tool: name, ToolStatus: status, Text: toolBody(message.Content())})
		case models.RoleSystem:
			if code, detail, ok := application.ParseNote(message.Content()); ok {
				rows = append(rows, state.ChatMessageRow{Role: state.ChatRoleNote, NoteCode: code, Text: detail})
			}
		}
	}
	return rows
}

// toolBody is the output of a stored tool message without its opening and closing markers.
func toolBody(content string) string {
	_, body, found := strings.Cut(content, "\n")
	if !found {
		return ""
	}
	return strings.TrimSuffix(body, "\n</tool_output>")
}

// chatTitleOf is the first line of a conversation's first message, cut to chatTitleRunes. It is empty when there is none.
func chatTitleOf(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	runes := []rune(strings.TrimSpace(line))
	if len(runes) > chatTitleRunes {
		return string(runes[:chatTitleRunes]) + "…"
	}
	return string(runes)
}
