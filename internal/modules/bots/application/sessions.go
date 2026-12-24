package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// defaultSessionHits is how many messages a session search returns when the caller gives no limit.
const defaultSessionHits = 10

// MessageInput is a message to record in a session.
type MessageInput struct {
	// SessionID is optional: empty starts a new session; an unknown id creates the session with that id.
	SessionID string
	Kind      models.SessionKind
	Role      models.Role
	Content   string
}

// RecordMessage appends a message to a session of a bot, creating the session if needed.
type RecordMessage struct{ deps MemoryDeps }

// NewRecordMessage builds the use case.
func NewRecordMessage(deps MemoryDeps) *RecordMessage { return &RecordMessage{deps: deps} }

// Execute fails with ErrBotNotFound, ErrInvalidID, ErrInvalidSession or ErrMemoryStorage. A session keeps the kind it
// was created with: a chat message cannot join a cron run.
func (u *RecordMessage) Execute(ctx context.Context, botID string, input MessageInput) (message models.Message, err error) {
	_, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return models.Message{}, fmt.Errorf("record message: %w", err)
	}
	defer closeStore(store, &err)

	sessionID := input.SessionID
	if sessionID == "" {
		sessionID = u.deps.IDs.NewID()
	}
	now := u.deps.Clock.Now()
	// Validate the whole message before anything is created, so a rejected message leaves no empty session behind.
	message, err = models.NewMessage(sessionID, input.Kind, input.Role, input.Content, now)
	if err != nil {
		return models.Message{}, fmt.Errorf("record message: %w", err)
	}
	session, err := store.GetSession(ctx, sessionID)
	switch {
	case errors.Is(err, berrors.ErrSessionNotFound):
		created, newErr := models.NewSession(sessionID, input.Kind, now)
		if newErr != nil {
			return models.Message{}, fmt.Errorf("record message: %w", newErr)
		}
		if err := store.CreateSession(ctx, created); err != nil {
			return models.Message{}, fmt.Errorf("record message: %w", err)
		}
	case err != nil:
		return models.Message{}, fmt.Errorf("record message: %w", err)
	case session.Kind() != input.Kind:
		return models.Message{}, fmt.Errorf("record message: %w: session %s is a %s session", berrors.ErrInvalidSession, sessionID, session.Kind())
	}
	if err := store.AppendMessage(ctx, message); err != nil {
		return models.Message{}, fmt.Errorf("record message: %w", err)
	}
	return message, nil
}

// SearchSessions finds past messages of a bot, chats and cron runs alike, with full-text search.
type SearchSessions struct{ deps MemoryDeps }

// NewSearchSessions builds the use case.
func NewSearchSessions(deps MemoryDeps) *SearchSessions { return &SearchSessions{deps: deps} }

// Execute fails with ErrBotNotFound or ErrInvalidMemory (an empty query). limit defaults to 10.
func (u *SearchSessions) Execute(ctx context.Context, botID string, query string, limit int) (hits []models.MessageHit, err error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("search sessions: %w: the query is required", berrors.ErrInvalidMemory)
	}
	if limit <= 0 {
		limit = defaultSessionHits
	}
	_, store, err := openBotMemory(ctx, u.deps, botID)
	if err != nil {
		return nil, fmt.Errorf("search sessions: %w", err)
	}
	defer closeStore(store, &err)
	hits, err = store.MatchMessages(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("search sessions: %w", err)
	}
	return hits, nil
}
