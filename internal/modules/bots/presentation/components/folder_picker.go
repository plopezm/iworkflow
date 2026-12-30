package components

import (
	"github.com/a-h/templ"

	"iworkflow/internal/core/folderpicker"
)

// workdirID is the id of the assigned directory field of the bot form with this key (see domID). The folder picker of that form
// replaces it out of band, so two forms open in two tabs never share it.
func workdirID(key string) string {
	return domID("bot-workdir", key)
}

// BotFolderTarget is the folder picker of the assigned directory of the bot form with this key. It browses the server, and it fills
// the workdir field of that form. The picker is shared (see internal/core/folderpicker): the composition root gives it the folder
// browser and the bot's folder check, so a folder the bot may not have is refused before it is chosen or created. Its ids and its
// field are the form's own, so the answer of one form never lands in another.
func BotFolderTarget(key string) folderpicker.Target {
	return folderpicker.Target{
		Base:      "/bots/directories",
		Container: domID("bot-folder-picker", key),
		Input:     "workdir",
		Swap:      "morph:outerHTML",
		Scope:     key,
		Field: func(value string, oob bool) templ.Component {
			return BotWorkdirInput(key, value, oob)
		},
	}
}

// workdirAttrs gives the assigned directory field of the form with this key its id, so the picker can replace it.
func workdirAttrs(key string) templ.Attributes {
	return templ.Attributes{"id": workdirID(key)}
}

// botOOB marks the field for an out-of-band swap when on is true.
func botOOB(on bool) templ.Attributes {
	if on {
		return templ.Attributes{"hx-swap-oob": "morph"}
	}
	return templ.Attributes{}
}
