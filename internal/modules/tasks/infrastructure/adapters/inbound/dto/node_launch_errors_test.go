package dto

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// launchTextIn is the text of a node launch refusal in one language.
func launchTextIn(t *testing.T, locale i18n.Locale, err error) string {
	t.Helper()
	refusal := NodeLaunchRefusal(err)
	require.NotNil(t, refusal, "a node launch refusal has translations")
	return refusal.Text(i18n.WithState(context.Background(), i18n.State{Locale: locale}))
}

// Every refusal of a start on a node is translated into the five supported languages, and each translation is its own
// text: the Spanish one is not the fallback of the others.
func TestNodeLaunchRefusalsAreTranslatedIntoEveryLanguage(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		err  error
		want map[i18n.Locale]string
	}{
		"chat": {
			err: werrors.NodeChatUnsupported(),
			want: map[i18n.Locale]string{
				i18n.En: "irelay nodes only run agents in terminal mode: switch the agent to terminal mode or run the task on this PC",
				i18n.Es: "los nodos irelay solo ejecutan agentes en modo terminal: cambia el modo del agente a terminal o ejecuta la tarea en este PC",
				i18n.Zh: "irelay 节点只运行终端模式的代理：请把代理切换为终端模式，或在本机运行该任务",
				i18n.De: "irelay-Knoten führen Agenten nur im Terminalmodus aus: Stelle den Agenten auf Terminal um oder führe die Aufgabe auf diesem PC aus",
				i18n.Fr: "les nœuds irelay n’exécutent les agents qu’en mode terminal : passez l’agent en mode terminal ou exécutez la tâche sur ce PC",
			},
		},
		"images": {
			err: werrors.NodeImagesUnsupported(),
			want: map[i18n.Locale]string{
				i18n.En: "an irelay node cannot take the images attached to the task: remove them or run the task on this PC",
				i18n.Es: "en un nodo irelay no se pueden adjuntar imágenes a la tarea: quítalas o ejecuta la tarea en este PC",
				i18n.Zh: "irelay 节点无法接收任务附带的图片：请移除它们，或在本机运行该任务",
				i18n.De: "Ein irelay-Knoten kann die Bilder der Aufgabe nicht übernehmen: Entferne sie oder führe die Aufgabe auf diesem PC aus",
				i18n.Fr: "un nœud irelay ne peut pas recevoir les images de la tâche : retirez-les ou exécutez la tâche sur ce PC",
			},
		},
		"agent": {
			err: werrors.NodeAgentUnsupported(),
			want: map[i18n.Locale]string{
				i18n.En: "irelay nodes only run Claude Code, in terminal mode: choose Claude Code for this task or run it on this PC",
				i18n.Es: "los nodos irelay solo ejecutan Claude Code en modo terminal: elige Claude Code para esta tarea o ejecútala en este PC",
				i18n.Zh: "irelay 节点只在终端模式下运行 Claude Code：请为此任务选择 Claude Code，或在本机运行",
				i18n.De: "irelay-Knoten führen nur Claude Code im Terminalmodus aus: Wähle für diese Aufgabe Claude Code oder führe sie auf diesem PC aus",
				i18n.Fr: "les nœuds irelay n’exécutent que Claude Code, en mode terminal : choisissez Claude Code pour cette tâche ou exécutez-la sur ce PC",
			},
		},
		"projects": {
			err: werrors.NodeProjectsUnsupported(),
			want: map[i18n.Locale]string{
				i18n.En: "tasks with several projects only run on this PC: irelay nodes do not have their folders",
				i18n.Es: "las tareas de varios proyectos solo se ejecutan en este PC: los nodos irelay no tienen sus carpetas",
				i18n.Zh: "多项目任务只能在本机运行：irelay 节点没有这些文件夹",
				i18n.De: "Aufgaben mit mehreren Projekten laufen nur auf diesem PC: irelay-Knoten haben deren Ordner nicht",
				i18n.Fr: "les tâches à plusieurs projets ne s’exécutent que sur ce PC : les nœuds irelay n’ont pas leurs dossiers",
			},
		},
		"related": {
			err: werrors.NodeRelatedUnsupported(),
			want: map[i18n.Locale]string{
				i18n.En: "tasks with related projects only run on this PC: their folders are not on the node",
				i18n.Es: "las tareas con proyectos relacionados solo se ejecutan en este PC: sus carpetas no están en el nodo",
				i18n.Zh: "带有关联项目的任务只能在本机运行：这些文件夹不在节点上",
				i18n.De: "Aufgaben mit verwandten Projekten laufen nur auf diesem PC: deren Ordner liegen nicht auf dem Knoten",
				i18n.Fr: "les tâches avec des projets liés ne s’exécutent que sur ce PC : leurs dossiers ne sont pas sur le nœud",
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, locale := range i18n.All {
				assert.Equal(t, tt.want[locale], launchTextIn(t, locale, tt.err), "text in %s", locale.Code())
			}
		})
	}
}

// A refusal wrapped by a caller is still translated, and any other error is not a node launch refusal.
func TestNodeLaunchRefusalMatchesWrappedErrorsOnly(t *testing.T) {
	t.Parallel()
	wrapped := fmt.Errorf("start: %w", werrors.NodeRelatedUnsupported())

	assert.NotNil(t, NodeLaunchRefusal(wrapped))
	assert.Nil(t, NodeLaunchRefusal(werrors.ErrNodeNotReady), "a node that is not ready keeps its own text")
	assert.Nil(t, NodeLaunchRefusal(werrors.InvalidState("iniciar", "running")))
	assert.Nil(t, NodeLaunchRefusal(nil))
}
