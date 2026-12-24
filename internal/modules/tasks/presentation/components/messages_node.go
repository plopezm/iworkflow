package components

import "iworkflow/internal/core/i18n"

// Texts of the run-on selector of a task, the field of the advanced options that picks the irelay node it runs on.
var (
	msgRunOn           = i18n.Msg{En: "Run on", Es: "Ejecutar en", Zh: "运行位置", De: "Ausführen auf", Fr: "Exécuter sur"}
	msgThisPC          = i18n.Msg{En: "This PC", Es: "Este PC", Zh: "本机", De: "Dieser PC", Fr: "Ce PC"}
	msgNodeUnavailable = i18n.Msg{En: "not available", Es: "no disponible", Zh: "不可用", De: "nicht verfügbar", Fr: "non disponible"}
	// msgRunOnDirty warns that the node receives only the committed code of the local repository.
	msgRunOnDirty = i18n.Msg{
		En: "The local repository has uncommitted changes. The node only receives committed code; uncommitted changes are not sent.",
		Es: "El repositorio local tiene cambios sin commitear. El nodo solo recibe código commiteado; los cambios sin commitear no se envían.",
		Zh: "本地仓库有未提交的更改。节点只接收已提交的代码，未提交的更改不会发送。",
		De: "Das lokale Repository hat nicht committete Änderungen. Der Knoten erhält nur committeten Code; nicht committete Änderungen werden nicht gesendet.",
		Fr: "Le dépôt local contient des modifications non commitées. Le nœud ne reçoit que le code commité ; les modifications non commitées ne sont pas envoyées.",
	}
	// msgRunOnNoPush says that the agent on the node cannot push: the node holds no git credentials.
	msgRunOnNoPush = i18n.Msg{
		En: "The agent on the node cannot push: the node has no git credentials.",
		Es: "El agente del nodo no puede hacer push: el nodo no tiene credenciales de git.",
		Zh: "节点上的代理无法推送：节点没有 git 凭据。",
		De: "Der Agent auf dem Knoten kann nicht pushen: Der Knoten hat keine Git-Zugangsdaten.",
		Fr: "L'agent sur le nœud ne peut pas faire de push : le nœud n'a pas d'identifiants git.",
	}
)
