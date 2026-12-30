package components

import (
	"github.com/a-h/templ"

	"iworkflow/internal/core/folderpicker"
)

// BotWorkdirID is the id of the assigned directory field of the bot form. The folder picker replaces it out of band.
const BotWorkdirID = "bot-workdir"

// BotFolderTarget is the folder picker of a bot's assigned directory. It browses the server, and it fills the workdir field of
// the bot form. The picker is shared (see internal/core/folderpicker): the composition root gives it the folder browser and the
// bot's folder check, so a folder the bot may not have is refused before it is chosen or created.
var BotFolderTarget = folderpicker.Target{
	Base:      "/bots/directories",
	Container: "bot-folder-picker",
	Input:     "workdir",
	Swap:      "morph:outerHTML",
	Field: func(value string, oob bool) templ.Component {
		return BotWorkdirInput(value, oob)
	},
}

// workdirAttrs gives the assigned directory field of the form its id, so the picker can replace it.
func workdirAttrs() templ.Attributes {
	return templ.Attributes{"id": BotWorkdirID}
}

// botOOB marks the field for an out-of-band swap when on is true.
func botOOB(on bool) templ.Attributes {
	if on {
		return templ.Attributes{"hx-swap-oob": "morph"}
	}
	return templ.Attributes{}
}
