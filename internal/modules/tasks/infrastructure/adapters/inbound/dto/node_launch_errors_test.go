package dto

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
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
				i18n.En: "an irelay node cannot take the files attached to the task: remove them or run the task on this PC",
				i18n.Es: "en un nodo irelay no se pueden adjuntar archivos a la tarea: quítalos o ejecuta la tarea en este PC",
				i18n.Zh: "irelay 节点无法接收任务附带的文件：请移除它们，或在本机运行该任务",
				i18n.De: "Ein irelay-Knoten kann die Dateien der Aufgabe nicht übernehmen: Entferne sie oder führe die Aufgabe auf diesem PC aus",
				i18n.Fr: "un nœud irelay ne peut pas recevoir les fichiers de la tâche : retirez-les ou exécutez la tâche sur ce PC",
			},
		},
		"program missing": {
			err: werrors.NodeProgramMissing("claude"),
			want: map[i18n.Locale]string{
				i18n.En: "the irelay node does not have this agent installed (its program is not on the node's PATH and it has no --agent-bin override): install it on the node or choose another agent",
				i18n.Es: "el nodo irelay no tiene instalado este agente (su programa no está en el PATH del nodo ni tiene una ruta --agent-bin): instálalo en el nodo o elige otro agente",
				i18n.Zh: "irelay 节点上未安装此代理（其程序不在节点的 PATH 中，也没有 --agent-bin 覆盖）：请在节点上安装，或选择其他代理",
				i18n.De: "Auf dem irelay-Knoten ist dieser Agent nicht installiert (sein Programm liegt nicht im PATH des Knotens und hat keine --agent-bin-Angabe): installiere ihn auf dem Knoten oder wähle einen anderen Agenten",
				i18n.Fr: "ce nœud irelay n’a pas cet agent installé (son programme n’est pas dans le PATH du nœud et n’a pas de --agent-bin) : installez-le sur le nœud ou choisissez un autre agent",
			},
		},
		"node predates the route": {
			err: werrors.NodeProgramsUnknown(),
			want: map[i18n.Locale]string{
				i18n.En: "this irelay node is older and does not say which agents it runs: update irelay on the node, or run the task on this PC",
				i18n.Es: "este nodo irelay es anterior y no informa de qué agentes ejecuta: actualiza irelay en el nodo o ejecuta la tarea en este PC",
				i18n.Zh: "此 irelay 节点版本较旧，不报告其可运行的代理：请在节点上更新 irelay，或在本机运行该任务",
				i18n.De: "Dieser irelay-Knoten ist älter und meldet nicht, welche Agenten er ausführt: aktualisiere irelay auf dem Knoten oder führe die Aufgabe auf diesem PC aus",
				i18n.Fr: "ce nœud irelay est plus ancien et ne dit pas quels agents il exécute : mettez irelay à jour sur le nœud ou exécutez la tâche sur ce PC",
			},
		},
		"agent": {
			err: werrors.NodeAgentUnsupported(),
			want: map[i18n.Locale]string{
				i18n.En: "irelay nodes run only Claude Code, pi and gentle-shell, in terminal mode: choose one of them for this task or run it on this PC",
				i18n.Es: "los nodos irelay solo ejecutan Claude Code, pi y gentle-shell en modo terminal: elige uno de ellos para esta tarea o ejecútala en este PC",
				i18n.Zh: "irelay 节点只在终端模式下运行 Claude Code、pi 和 gentle-shell：请为此任务选择其中一个，或在本机运行",
				i18n.De: "irelay-Knoten führen nur Claude Code, pi und gentle-shell im Terminalmodus aus: Wähle für diese Aufgabe eines davon oder führe sie auf diesem PC aus",
				i18n.Fr: "les nœuds irelay n’exécutent que Claude Code, pi et gentle-shell, en mode terminal : choisissez l’un d’eux pour cette tâche ou exécutez-la sur ce PC",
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
		"base missing": {
			err: fmt.Errorf("empaquetar la base %q de /repo: %w", "origin/gone", outbound.ErrNodeBaseMissing),
			want: map[i18n.Locale]string{
				i18n.En: "the base branch does not exist on this PC or on its remote: check its name, or create it before starting the task",
				i18n.Es: "la rama base no existe en este PC ni en su remoto: revisa su nombre o créala antes de iniciar la tarea",
				i18n.Zh: "基础分支在本机和其远程上都不存在：请检查名称，或在启动任务前创建它",
				i18n.De: "Die Basis-Branch existiert weder auf diesem PC noch auf ihrem Remote: prüfe den Namen oder lege sie an, bevor du die Aufgabe startest",
				i18n.Fr: "la branche de base n’existe ni sur ce PC ni sur son distant : vérifiez son nom ou créez-la avant de démarrer la tâche",
			},
		},
		"result not synced": {
			err: fmt.Errorf("%w: %w", werrors.ErrNodeNotReady, werrors.NodeResultNotSynced()),
			want: map[i18n.Locale]string{
				i18n.En: "the result of the task is not synced to this PC yet: try again when its node is online",
				i18n.Es: "el resultado de la tarea todavía no está sincronizado en este PC",
				i18n.Zh: "任务的结果尚未同步到本机：请等节点恢复在线后重试",
				i18n.De: "Das Ergebnis der Aufgabe ist noch nicht auf diesen PC synchronisiert: Versuche es erneut, sobald der Knoten online ist",
				i18n.Fr: "le résultat de la tâche n’est pas encore synchronisé sur ce PC : réessayez quand son nœud est en ligne",
			},
		},
		"base not sent": {
			err: fmt.Errorf("%w: %w", werrors.ErrNodeNotReady, werrors.NodeBaseNotSendable()),
			want: map[i18n.Locale]string{
				i18n.En: "this PC cannot send the base of the task to its node",
				i18n.Es: "este PC no puede enviar la base al nodo",
				i18n.Zh: "本机无法把任务的基础分支发送到节点",
				i18n.De: "Dieser PC kann die Basis der Aufgabe nicht an ihren Knoten senden",
				i18n.Fr: "ce PC ne peut pas envoyer la base de la tâche à son nœud",
			},
		},
		"not ready": {
			err: fmt.Errorf("%w: el nodo no respondió a crear el worktree: timeout", werrors.ErrNodeNotReady),
			want: map[i18n.Locale]string{
				i18n.En: "this step cannot run on the other PC right now: check that its irelay node is running, then try again",
				i18n.Es: "este paso no se puede ejecutar ahora en el otro PC: comprueba que su nodo irelay está en marcha y vuelve a intentarlo",
				i18n.Zh: "此步骤目前无法在另一台 PC 上执行：请检查其 irelay 节点是否正在运行，然后重试",
				i18n.De: "Dieser Schritt kann auf dem anderen PC gerade nicht ausgeführt werden: Prüfe, ob sein irelay-Knoten läuft, und versuche es erneut",
				i18n.Fr: "cette étape ne peut pas s’exécuter sur l’autre PC pour le moment : vérifiez que son nœud irelay tourne, puis réessayez",
			},
		},
		"base refresh failed": {
			err: fmt.Errorf("empaquetar la base %q de /repo: %w", "origin/main", werrors.NodeBaseRefreshFailed("origin/main")),
			want: map[i18n.Locale]string{
				i18n.En: "could not refresh the base from its remote: it did not answer, timed out or refused access. Try again",
				i18n.Es: "no se pudo actualizar la base desde su remoto: no respondió, agotó el tiempo o rechazó el acceso. Vuelve a intentarlo",
				i18n.Zh: "无法从其远程更新基础分支：远程没有响应、超时或拒绝访问。请稍后重试",
				i18n.De: "Die Basis konnte nicht von ihrem Remote aktualisiert werden: Er hat nicht geantwortet, das Zeitlimit wurde überschritten oder der Zugriff verweigert. Versuche es erneut",
				i18n.Fr: "impossible de mettre à jour la base depuis son distant : il n’a pas répondu, a dépassé le délai ou refusé l’accès. Réessayez",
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
	assert.NotNil(t, NodeLaunchRefusal(werrors.ErrNodeNotReady), "a node that is not ready is translated too")
	assert.Nil(t, NodeLaunchRefusal(werrors.InvalidState("iniciar", "running")))
	assert.Nil(t, NodeLaunchRefusal(nil))
}
