package components

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
)

// The workspaces and tasks toolsets have a label in every language of the bots screen.
func TestWorkspacesAndTasksToolsetsHaveALabelInEveryLanguage(t *testing.T) {
	want := map[string][2]string{
		"en": {
			"Workspaces: list, and register a folder after your approval",
			"Tasks: list and read, and create or start after your approval",
		},
		"es": {
			"Workspaces: listar, y registrar una carpeta tras tu aprobación",
			"Tareas: listar y leer, y crear o iniciar tras tu aprobación",
		},
		"zh": {
			"Workspaces: list, and register a folder after your approval",
			"Tasks: list and read, and create or start after your approval",
		},
		"de": {
			"Workspaces: list, and register a folder after your approval",
			"Tasks: list and read, and create or start after your approval",
		},
		"fr": {
			"Workspaces: list, and register a folder after your approval",
			"Tasks: list and read, and create or start after your approval",
		},
	}
	for code, labels := range want {
		ctx := i18n.WithState(context.Background(), i18n.Detect("iw-lang="+code))
		assert.Equal(t, labels[0], toolsetText(ctx, "workspaces"), code)
		assert.Equal(t, labels[1], toolsetText(ctx, "tasks"), code)
	}
}
