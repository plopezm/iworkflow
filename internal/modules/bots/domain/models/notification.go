package models

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// Limits of a notification.
const (
	maxNotificationTitleLength = 200
	maxNotificationBodyLength  = 4000
)

// Notification is an in-app message a bot sent, through the notify tool. It stays in the app's list for the bot that
// sent it. Its title is one line; its body may hold line breaks.
type Notification struct {
	id        string
	botID     string
	title     string
	body      string
	createdAt time.Time
}

// NewNotification validates the text and builds the notification stamped with now.
func NewNotification(id string, botID string, title string, body string, now time.Time) (Notification, error) {
	if err := ValidateID(id); err != nil {
		return Notification{}, fmt.Errorf("%w: %w", berrors.ErrInvalidNotification, err)
	}
	if err := ValidateID(botID); err != nil {
		return Notification{}, fmt.Errorf("%w: %w", berrors.ErrInvalidNotification, err)
	}
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	switch {
	case title == "":
		return Notification{}, fmt.Errorf("%w: the title is required", berrors.ErrInvalidNotification)
	case utf8.RuneCountInString(title) > maxNotificationTitleLength:
		return Notification{}, fmt.Errorf("%w: the title is longer than %d characters", berrors.ErrInvalidNotification, maxNotificationTitleLength)
	case strings.ContainsAny(title, "\r\n") || hasControlText(title):
		return Notification{}, fmt.Errorf("%w: the title holds a control character or a line break", berrors.ErrInvalidNotification)
	case body == "":
		return Notification{}, fmt.Errorf("%w: the body is required", berrors.ErrInvalidNotification)
	case utf8.RuneCountInString(body) > maxNotificationBodyLength:
		return Notification{}, fmt.Errorf("%w: the body is longer than %d characters", berrors.ErrInvalidNotification, maxNotificationBodyLength)
	case hasControlText(strings.NewReplacer("\n", " ", "\t", " ").Replace(body)):
		return Notification{}, fmt.Errorf("%w: the body holds a control character", berrors.ErrInvalidNotification)
	}
	return Notification{id: id, botID: botID, title: title, body: body, createdAt: now}, nil
}

// RestoreNotification rebuilds a stored notification, validating it again.
func RestoreNotification(id string, botID string, title string, body string, createdAt time.Time) (Notification, error) {
	notification, err := NewNotification(id, botID, title, body, createdAt)
	if err != nil {
		return Notification{}, err
	}
	return notification, nil
}

// ID is the identifier of the notification.
func (n Notification) ID() string { return n.id }

// BotID is the bot that sent it.
func (n Notification) BotID() string { return n.botID }

// Title is the one-line headline.
func (n Notification) Title() string { return n.title }

// Body is the text of the notification.
func (n Notification) Body() string { return n.body }

// CreatedAt is when the bot sent it.
func (n Notification) CreatedAt() time.Time { return n.createdAt }

func hasControlText(text string) bool {
	for _, r := range text {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
