package components

import (
	"context"
	"fmt"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/presentation/state"
)

// User-facing texts of the refusals of a bot's folder. The folder check of the domain keeps its English for the logs; the screens
// say the reason in the language of the request.
var (
	msgFolderUnknownData  = i18n.Msg{En: "the app data folder is unknown", Es: "no se conoce la carpeta de datos", Zh: "应用数据文件夹未知", De: "Der Datenordner der App ist unbekannt", Fr: "le dossier de données de l'application est inconnu"}
	msgFolderInsideData   = i18n.Msg{En: "the bot's directory %s is inside the app data folder", Es: "el directorio del bot %s está dentro de la carpeta de datos de la app", Zh: "机器人的目录 %s 位于应用数据文件夹内", De: "das Verzeichnis des Bots %s liegt im Datenordner der App", Fr: "le répertoire du bot %s est dans le dossier de données de l'application"}
	msgFolderContainsData = i18n.Msg{En: "the bot's directory %s contains the app data folder", Es: "el directorio del bot %s contiene la carpeta de datos de la app", Zh: "机器人的目录 %s 包含应用数据文件夹", De: "das Verzeichnis des Bots %s enthält den Datenordner der App", Fr: "le répertoire du bot %s contient le dossier de données de l'application"}
	msgFolderUnresolved   = i18n.Msg{En: "the bot's directory %s cannot be resolved", Es: "no se puede resolver el directorio del bot %s", Zh: "无法解析机器人的目录 %s", De: "Das Verzeichnis des Bots %s kann nicht aufgelöst werden", Fr: "le répertoire du bot %s ne peut pas être résolu"}
)

// Reason codes of a refused folder, the values of the domain's folder reasons.
const (
	folderReasonInside     = "inside_data"
	folderReasonContains   = "contains_data"
	folderReasonUnresolved = "unresolved"
)

// FolderRefusalWords is why a bot's folder is refused, in the language of ctx: reason is the domain's code and path the folder.
func FolderRefusalWords(ctx context.Context, reason string, path string) string {
	switch reason {
	case folderReasonInside:
		return fmt.Sprintf(msgFolderInsideData.T(ctx), path)
	case folderReasonContains:
		return fmt.Sprintf(msgFolderContainsData.T(ctx), path)
	case folderReasonUnresolved:
		return fmt.Sprintf(msgFolderUnresolved.T(ctx), path)
	}
	return msgFolderUnknownData.T(ctx)
}

// KnowledgeFailureWords is why an ingest of a source was refused or failed, in the language of ctx. failure is the code of the
// application, which is the code the screen knows.
func KnowledgeFailureWords(ctx context.Context, failure string) string {
	return knowledgeFailureText(ctx, state.KnowledgeFailure(failure))
}
