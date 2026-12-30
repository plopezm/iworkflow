package di

import (
	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/modules/bots/presentation/components"
)

// WithFolderBrowser gives the bots' folder picker the folders of the server: the list and the creation the composition root
// shares with the workspaces picker. The picker judges every folder it would choose or create with the bot's own folder check
// (models.CheckBotFolder) before it lists the choice or creates it, so the browser cannot place a bot in the data folder.
// Without it the picker is not mounted.
func WithFolderBrowser(browser folderpicker.Browser) ModuleOption {
	return func(s *moduleSettings) { s.folderBrowser = browser }
}

// newFolderPicker builds the picker of the bot's assigned directory over browser, judged by the bot folder check. It is nil when
// browser has no list or no creation.
func newFolderPicker(browser folderpicker.Browser, folders botFolders) *folderpicker.Handler {
	if browser.List == nil || browser.Create == nil {
		return nil
	}
	browser.Check = folders.Check
	return folderpicker.NewScoped(components.BotFolderTarget, browser)
}
