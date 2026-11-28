package components

import (
	"github.com/a-h/templ"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// liveAttrs converts the live attribute set of a fragment into the attributes a templ element spreads. A chat task gets
// none, so its markup is the static one.
func liveAttrs(view state.TaskDetailView, path string) templ.Attributes {
	live := state.LiveAttrs(view, path)
	if live == nil {
		return templ.Attributes{}
	}
	attrs := templ.Attributes{}
	for key, value := range live {
		attrs[key] = value
	}
	return attrs
}
