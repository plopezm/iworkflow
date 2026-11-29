package components_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agents_files/presentation/components"
	"iworkflow/internal/modules/agents_files/presentation/state"
)

func TestEditorWiresTheSaveAndStateEndpointsAndOffersTheMarkdownSwitch(t *testing.T) {
	view := state.EditView{ID: "6f1c2a3e-0000-4000-8000-000000000001", Draft: "# Reglas\n", Loaded: "# Reglas\n"}

	out := render(t, spanish(), components.Editor(view))

	require.Contains(t, out, `hx-post="/agents-files/6f1c2a3e-0000-4000-8000-000000000001/content"`)
	require.Contains(t, out, `hx-post="/agents-files/6f1c2a3e-0000-4000-8000-000000000001/content/state"`)
	require.Contains(t, out, `data-md-form="/markdown/preview"`)
	require.Contains(t, out, `aria-label="Contenido del fichero"`)
	require.NotContains(t, out, "Cambios sin guardar")
}

func TestEditorStateUpdateIsOutOfBandAndLabelsADirtyDraft(t *testing.T) {
	view := state.EditView{ID: "f1", Draft: "# nuevo\n", Loaded: "# viejo\n"}

	out := render(t, spanish(), components.EditorStateUpdate(view))

	require.Contains(t, out, `hx-swap-oob="true"`)
	require.Contains(t, out, "Cambios sin guardar")
	require.Contains(t, out, `hx-swap-oob="innerHTML:#agents-edit-f1-gutter"`)
}
