// Package components holds the templ components of the relay nodes settings section.
package components

import (
	"context"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/relay_nodes/presentation/state"
)

// User-facing texts of the relay nodes card.
var (
	msgLoading           = i18n.Msg{En: "Loading…", Es: "Cargando…", Zh: "加载中…", De: "Wird geladen…", Fr: "Chargement…"}
	msgCardTitle         = i18n.Msg{En: "Relay nodes", Es: "Nodos relay", Zh: "中继节点", De: "Relay-Knoten", Fr: "Nœuds relais"}
	msgCardHelp          = i18n.Msg{En: "PCs that run irelay. Add each one with the host:port it listens on and the certificate fingerprint irelay prints when it starts. Tasks can run on an online node; a revoked node is never used.", Es: "PCs que ejecutan irelay. Añade cada uno con el host:puerto en el que escucha y la huella del certificado que irelay muestra al arrancar. Las tareas pueden ejecutarse en un nodo en línea; un nodo revocado nunca se usa.", Zh: "运行 irelay 的电脑。请填写每台的监听地址（主机:端口）以及 irelay 启动时显示的证书指纹。任务可以在在线节点上运行；已吊销的节点永远不会被使用。", De: "PCs, auf denen irelay läuft. Trage jeden mit dem Host:Port, auf dem er lauscht, und dem Zertifikat-Fingerprint ein, den irelay beim Start ausgibt. Aufgaben können auf einem online Knoten laufen; ein widerrufener Knoten wird nie verwendet.", Fr: "PC qui exécutent irelay. Ajoutez chacun avec l'hôte:port sur lequel il écoute et l'empreinte du certificat qu'irelay affiche au démarrage. Les tâches peuvent s'exécuter sur un nœud en ligne ; un nœud révoqué n'est jamais utilisé."}
	msgName              = i18n.Msg{En: "Name", Es: "Nombre", Zh: "名称", De: "Name", Fr: "Nom"}
	msgAddress           = i18n.Msg{En: "Address (host:port)", Es: "Dirección (host:puerto)", Zh: "地址（主机:端口）", De: "Adresse (Host:Port)", Fr: "Adresse (hôte:port)"}
	msgFingerprint       = i18n.Msg{En: "Fingerprint (SHA-256)", Es: "Huella (SHA-256)", Zh: "指纹（SHA-256）", De: "Fingerprint (SHA-256)", Fr: "Empreinte (SHA-256)"}
	msgMasterLabel       = i18n.Msg{En: "Master fingerprint (SHA-256)", Es: "Huella del maestro (SHA-256)", Zh: "主控端指纹（SHA-256）", De: "Master-Fingerprint (SHA-256)", Fr: "Empreinte du maître (SHA-256)"}
	msgMasterHelp        = i18n.Msg{En: "Give this value to each node as --master-fingerprint (or IRELAY_MASTER_FINGERPRINT). Click the field to select it, then copy it.", Es: "Dale este valor a cada nodo como --master-fingerprint (o IRELAY_MASTER_FINGERPRINT). Haz clic en el campo para seleccionarlo y cópialo.", Zh: "将此值作为 --master-fingerprint（或 IRELAY_MASTER_FINGERPRINT）提供给每个节点。点击该字段即可选中，然后复制。", De: "Gib diesen Wert jedem Knoten als --master-fingerprint (oder IRELAY_MASTER_FINGERPRINT). Klicke auf das Feld, um es auszuwählen, und kopiere es.", Fr: "Donnez cette valeur à chaque nœud en --master-fingerprint (ou IRELAY_MASTER_FINGERPRINT). Cliquez sur le champ pour le sélectionner, puis copiez-le."}
	msgMasterUnavailable = i18n.Msg{En: "The fingerprint of this PC is not available right now.", Es: "La huella de este PC no está disponible ahora mismo.", Zh: "暂时无法获取本机的指纹。", De: "Der Fingerprint dieses PCs ist gerade nicht verfügbar.", Fr: "L'empreinte de ce PC n'est pas disponible pour le moment."}
	msgAdd               = i18n.Msg{En: "Add node", Es: "Añadir nodo", Zh: "添加节点", De: "Knoten hinzufügen", Fr: "Ajouter le nœud"}
	msgEmpty             = i18n.Msg{En: "No nodes yet.", Es: "Todavía no hay nodos.", Zh: "还没有节点。", De: "Noch keine Knoten.", Fr: "Aucun nœud pour l'instant."}
	msgRevoke            = i18n.Msg{En: "Revoke", Es: "Revocar", Zh: "吊销", De: "Widerrufen", Fr: "Révoquer"}
	msgRestore           = i18n.Msg{En: "Restore", Es: "Restaurar", Zh: "恢复", De: "Wiederherstellen", Fr: "Rétablir"}
	msgRemove            = i18n.Msg{En: "Remove", Es: "Eliminar", Zh: "移除", De: "Entfernen", Fr: "Supprimer"}
	msgStateOnline       = i18n.Msg{En: "Online", Es: "En línea", Zh: "在线", De: "Online", Fr: "En ligne"}
	msgStateOffline      = i18n.Msg{En: "Offline", Es: "Sin conexión", Zh: "离线", De: "Offline", Fr: "Hors ligne"}
	msgStateRevoked      = i18n.Msg{En: "Revoked", Es: "Revocado", Zh: "已吊销", De: "Widerrufen", Fr: "Révoqué"}
	msgStateUntrusted    = i18n.Msg{En: "Untrusted certificate", Es: "Certificado no fiable", Zh: "证书不受信任", De: "Zertifikat nicht vertrauenswürdig", Fr: "Certificat non fiable"}
	msgStateIncompat     = i18n.Msg{En: "Incompatible version", Es: "Versión incompatible", Zh: "版本不兼容", De: "Inkompatible Version", Fr: "Version incompatible"}
	msgStateUnchecked    = i18n.Msg{En: "Not checked", Es: "Sin comprobar", Zh: "未检查", De: "Nicht geprüft", Fr: "Non vérifié"}
	msgErrName           = i18n.Msg{En: "The name must have 1 to 60 characters.", Es: "El nombre debe tener entre 1 y 60 caracteres.", Zh: "名称必须为 1 到 60 个字符。", De: "Der Name muss 1 bis 60 Zeichen lang sein.", Fr: "Le nom doit comporter de 1 à 60 caractères."}
	msgErrAddress        = i18n.Msg{En: "The address must be host:port, with a port from 1 to 65535.", Es: "La dirección debe ser host:puerto, con un puerto de 1 a 65535.", Zh: "地址必须是主机:端口，端口范围为 1 到 65535。", De: "Die Adresse muss Host:Port sein, mit einem Port von 1 bis 65535.", Fr: "L'adresse doit être hôte:port, avec un port de 1 à 65535."}
	msgErrFingerprint    = i18n.Msg{En: "The fingerprint must be the 64 hexadecimal characters irelay prints (SHA-256).", Es: "La huella debe ser los 64 caracteres hexadecimales que muestra irelay (SHA-256).", Zh: "指纹必须是 irelay 显示的 64 个十六进制字符（SHA-256）。", De: "Der Fingerprint muss die 64 hexadezimalen Zeichen sein, die irelay ausgibt (SHA-256).", Fr: "L'empreinte doit être les 64 caractères hexadécimaux affichés par irelay (SHA-256)."}
	msgErrDuplicate      = i18n.Msg{En: "A node with that name or address already exists.", Es: "Ya existe un nodo con ese nombre o dirección.", Zh: "已存在同名或同地址的节点。", De: "Ein Knoten mit diesem Namen oder dieser Adresse existiert bereits.", Fr: "Un nœud avec ce nom ou cette adresse existe déjà."}
	msgErrFailed         = i18n.Msg{En: "The change could not be saved.", Es: "No se ha podido guardar el cambio.", Zh: "无法保存更改。", De: "Die Änderung konnte nicht gespeichert werden.", Fr: "La modification n'a pas pu être enregistrée."}
)

// errorText is the message of a failed action.
func errorText(ctx context.Context, key state.ErrorKey) string {
	switch key {
	case state.ErrInvalidName:
		return msgErrName.T(ctx)
	case state.ErrInvalidAddress:
		return msgErrAddress.T(ctx)
	case state.ErrInvalidFingerprint:
		return msgErrFingerprint.T(ctx)
	case state.ErrDuplicate:
		return msgErrDuplicate.T(ctx)
	default:
		return msgErrFailed.T(ctx)
	}
}

// stateText is the label of a node state; an empty state is a node not probed yet.
func stateText(ctx context.Context, nodeState string) string {
	switch nodeState {
	case "online":
		return msgStateOnline.T(ctx)
	case "offline":
		return msgStateOffline.T(ctx)
	case "revoked":
		return msgStateRevoked.T(ctx)
	case "untrusted":
		return msgStateUntrusted.T(ctx)
	case "incompatible":
		return msgStateIncompat.T(ctx)
	default:
		return msgStateUnchecked.T(ctx)
	}
}
