package di

import (
	"context"
	"errors"

	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/modules/bots/domain/models"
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
	browser.Check = localizedFolderCheck(folders.Check)
	return folderpicker.NewScoped(components.BotFolderTarget, browser)
}

// localizedFolderCheck is the bot's folder check of the pickers: a refused folder keeps its log text, and the picker shows the
// reason in the language of the request.
func localizedFolderCheck(check func(ctx context.Context, path string) error) func(ctx context.Context, path string) error {
	return func(ctx context.Context, path string) error {
		err := check(ctx, path)
		var refusal models.FolderRefusal
		if !errors.As(err, &refusal) {
			return err
		}
		return folderpicker.Refusal{English: err.Error(), Words: func(ctx context.Context) string {
			return components.FolderRefusalWords(ctx, string(refusal.Reason), refusal.Path)
		}}
	}
}
