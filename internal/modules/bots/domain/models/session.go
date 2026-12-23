package models

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// maxMessageLength is the longest message, in characters.
const maxMessageLength = 20000

// SessionKind says where a conversation came from: a chat with the user, or a scheduled run.
type SessionKind string

const (
	// SessionChat is a conversation in the app.
	SessionChat SessionKind = "chat"
	// SessionCron is a run of a schedule.
	SessionCron SessionKind = "cron"
)

// Role says who wrote a message.
type Role string

const (
	// RoleUser is the person talking to the bot.
	RoleUser Role = "user"
	// RoleAssistant is the bot.
	RoleAssistant Role = "assistant"
	// RoleTool is the output of a tool the bot called.
	RoleTool Role = "tool"
	// RoleSystem is an instruction or a note added by iworkflow.
	RoleSystem Role = "system"
)

// Session is a conversation or a run stored in a bot's file.
type Session struct {
	id        string
	kind      SessionKind
	createdAt time.Time
}

// NewSession validates a new session stamped with now.
func NewSession(id string, kind SessionKind, now time.Time) (Session, error) {
	if err := ValidateID(id); err != nil {
		return Session{}, err
	}
	return RestoreSession(id, kind, now)
}

// RestoreSession rebuilds a stored session, validating it again.
func RestoreSession(id string, kind SessionKind, createdAt time.Time) (Session, error) {
	if err := ValidateID(id); err != nil {
		return Session{}, err
	}
	if kind != SessionChat && kind != SessionCron {
		return Session{}, sessionError(fmt.Sprintf("%q is not a session kind", kind))
	}
	return Session{id: id, kind: kind, createdAt: createdAt}, nil
}

// ID is the identifier of the session.
func (s Session) ID() string { return s.id }

// Kind says whether the session is a chat or a scheduled run.
func (s Session) Kind() SessionKind { return s.kind }

// CreatedAt is when the session started.
func (s Session) CreatedAt() time.Time { return s.createdAt }

// Message is one entry of a session, not yet stored.
type Message struct {
	sessionID string
	kind      SessionKind
	role      Role
	content   string
	createdAt time.Time
}

// NewMessage validates a message of a session stamped with now. The content is trimmed and must not be empty.
func NewMessage(sessionID string, kind SessionKind, role Role, content string, now time.Time) (Message, error) {
	if err := ValidateID(sessionID); err != nil {
		return Message{}, err
	}
	if kind != SessionChat && kind != SessionCron {
		return Message{}, sessionError(fmt.Sprintf("%q is not a session kind", kind))
	}
	switch role {
	case RoleUser, RoleAssistant, RoleTool, RoleSystem:
	default:
		return Message{}, sessionError(fmt.Sprintf("%q is not a role", role))
	}
	content = strings.TrimSpace(content)
	switch {
	case content == "":
		return Message{}, sessionError("the content is required")
	case utf8.RuneCountInString(content) > maxMessageLength:
		return Message{}, sessionError("the content is too long")
	}
	return Message{sessionID: sessionID, kind: kind, role: role, content: content, createdAt: now}, nil
}

// RestoreMessage rebuilds a stored message, validating it again.
func RestoreMessage(sessionID string, kind SessionKind, role Role, content string, createdAt time.Time) (Message, error) {
	return NewMessage(sessionID, kind, role, content, createdAt)
}

// SessionID is the session the message belongs to.
func (m Message) SessionID() string { return m.sessionID }

// Kind is the kind of the session the message belongs to.
func (m Message) Kind() SessionKind { return m.kind }

// Role is who wrote the message.
func (m Message) Role() Role { return m.role }

// Content is the text of the message.
func (m Message) Content() string { return m.content }

// CreatedAt is when the message was recorded.
func (m Message) CreatedAt() time.Time { return m.createdAt }

// MessageHit is a message found by search.
type MessageHit struct {
	SessionID string
	Kind      SessionKind
	Role      Role
	Content   string
	CreatedAt time.Time
}

func sessionError(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidSession, reason)
}

// SessionSummary is a session with the text of its first user message, for the lists of conversations. FirstUser is empty
// when the session has no user message.
type SessionSummary struct {
	session   Session
	firstUser string
}

// NewSessionSummary pairs a session with the text of its first user message.
func NewSessionSummary(session Session, firstUser string) SessionSummary {
	return SessionSummary{session: session, firstUser: firstUser}
}

// Session is the session the summary describes.
func (s SessionSummary) Session() Session { return s.session }

// FirstUser is the text of the first message the user wrote in the session, or empty.
func (s SessionSummary) FirstUser() string { return s.firstUser }
