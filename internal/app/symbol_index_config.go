package app

import (
	"time"

	projecttreesymbols "iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
)

// localIndexMaxAge bounds how old the symbol index of a local workspace may get before a search refreshes it. Changes made
// outside the app (an editor, a script, git in a terminal) send no signal, so without a bound they stay invisible until an
// unrelated signal arrives. Ten seconds keeps that window short; a refresh runs only when a search asks for the root.
const localIndexMaxAge = 10 * time.Second

// localSymbolsConfig is the configuration of the symbol index of the local app.
func localSymbolsConfig(dataDir string) projecttreesymbols.Config {
	return projecttreesymbols.Config{
		IndexDir:    projecttreesymbols.DefaultIndexDir(dataDir),
		IndexMaxAge: localIndexMaxAge,
	}
}
