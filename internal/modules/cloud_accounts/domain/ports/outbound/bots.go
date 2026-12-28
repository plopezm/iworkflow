package outbound

import "context"

// BotRef is a bot as the cloud accounts feature names it: its id, and the name the user reads.
type BotRef struct {
	ID   string
	Name string
}

// BotCatalog lists the bots an account can be assigned to. The bots module provides it through the composition root, so
// this feature never imports the bots module.
type BotCatalog interface {
	// ListBots returns every bot, in the order the screen shows them.
	ListBots(ctx context.Context) ([]BotRef, error)
}
