package application

import (
	"context"
	"errors"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// NotifyDeps are the collaborators of the notification use cases.
type NotifyDeps struct {
	Notifications outbound.NotificationRepository
	Bots          outbound.BotRepository
	Clock         outbound.ScheduleClock
	IDs           outbound.IDGenerator
}

// Notify stores an in-app notification the bot sent.
type Notify struct{ deps NotifyDeps }

// NewNotify builds the use case.
func NewNotify(deps NotifyDeps) *Notify { return &Notify{deps: deps} }

// Execute checks that the bot exists, then stores the notification. It fails with ErrBotNotFound or
// ErrInvalidNotification.
func (u *Notify) Execute(ctx context.Context, botID string, title string, body string) (models.Notification, error) {
	if _, err := u.deps.Bots.GetBot(ctx, botID); err != nil {
		return models.Notification{}, fmt.Errorf("notify: %w", err)
	}
	notification, err := models.NewNotification(u.deps.IDs.NewID(), botID, title, body, u.deps.Clock.Now())
	if err != nil {
		return models.Notification{}, fmt.Errorf("notify: %w", err)
	}
	if err := u.deps.Notifications.SaveNotification(ctx, notification); err != nil {
		return models.Notification{}, fmt.Errorf("notify: %w", err)
	}
	return notification, nil
}

// Announce stores a notification under id, unless one is stored under that id already: the notice of a request is stored once,
// however many calls wait for the request. A missing bot is ErrBotNotFound; a failed write is reported as it is.
func (u *Notify) Announce(ctx context.Context, botID string, id string, title string, body string) error {
	if _, err := u.deps.Bots.GetBot(ctx, botID); err != nil {
		return fmt.Errorf("notify: %w", err)
	}
	notification, err := models.NewNotification(id, botID, title, body, u.deps.Clock.Now())
	if err != nil {
		return fmt.Errorf("notify: %w", err)
	}
	if err := u.deps.Notifications.SaveNotification(ctx, notification); err != nil {
		if errors.Is(err, berrors.ErrNotificationExists) {
			return nil
		}
		return fmt.Errorf("notify: %w", err)
	}
	return nil
}

// ListNotifications returns the newest notifications of the bot.
type ListNotifications struct{ deps NotifyDeps }

// NewListNotifications builds the use case.
func NewListNotifications(deps NotifyDeps) *ListNotifications { return &ListNotifications{deps: deps} }

// Execute returns at most limit notifications, newest first; zero means twenty and the most is two hundred.
func (u *ListNotifications) Execute(ctx context.Context, botID string, limit int) ([]models.Notification, error) {
	notifications, err := u.deps.Notifications.ListNotifications(ctx, botID, clampLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	return notifications, nil
}
