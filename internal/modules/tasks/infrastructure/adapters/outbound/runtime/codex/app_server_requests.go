package codex

import (
	"strings"
	"unicode/utf8"

	"iworkflow/internal/modules/tasks/domain/models"
)

// The requests codex sends and the dialog each one opens. A request is shown whole or it is declined: nothing is granted or
// approved with part of its content hidden.

const (
	// maxListedFiles is the most lines a request dialog lists; a longer listing is declined, never shown in part.
	maxListedFiles = 30
	// maxListChars bounds the text a request dialog lists; a longer listing is declined, never shown in part.
	maxListChars = 2_000
	// userInputCancelled is the JSON-RPC error codex gets when the user does not answer a question.
	userInputCancelled = -32000
	// grantScopeTurn is the scope of a permission grant: it lasts for the turn that asked for it.
	grantScopeTurn = "turn"
	methodFileApp  = "item/fileChange/requestApproval"
	methodPerms    = "item/permissions/requestApproval"
	methodUserIn   = "item/tool/requestUserInput"
)

// listing joins the lines a dialog shows. It fails when they do not fit whole, or when there are none.
func listing(lines []string) (string, bool) {
	if len(lines) == 0 || len(lines) > maxListedFiles {
		return "", false
	}
	text := strings.Join(lines, "\n")
	return text, utf8.RuneCountInString(text) <= maxListChars
}

// confirmOf is the confirm dialog of text; an empty text has no message.
func confirmOf(text string) models.ConfirmDialog {
	kind := models.ConfirmDialog{}
	if text != "" {
		kind.Message = &text
	}
	return kind
}

// declineWithNotice answers a request with result and tells the user why it was not shown.
func (p *appServerProtocol) declineWithNotice(id any, result map[string]any, message string) []models.AgentEvent {
	p.reply(id, result)
	return []models.AgentEvent{models.Notice{Level: models.NoticeWarning, Message: message}}
}

// refuseRequest answers a request iworkflow does not serve with a JSON-RPC error, and tells the user why.
func (p *appServerProtocol) refuseRequest(id any, method string, message string) []models.AgentEvent {
	p.replyError(id, methodNotFound, "iworkflow no atiende la petición "+method)
	return []models.AgentEvent{models.Notice{Level: models.NoticeWarning, Message: message}}
}

// openDialog keeps the request waiting for the user's answer and asks through the dialog. Nothing is answered here.
func (p *appServerProtocol) openDialog(id any, approval appApproval, title string, kind models.DialogKind) []models.AgentEvent {
	key := idKey(id)
	approval.rpcID = id
	p.approvals[key] = approval
	return []models.AgentEvent{models.DialogRequested{Request: models.DialogRequest{ID: key, Title: title, Kind: kind}}}
}

// decodeServerRequest answers the requests of the app-server. The approvals and the user input open dialogs; every other
// request is refused with a notice, because iworkflow does not serve it.
func (p *appServerProtocol) decodeServerRequest(method string, id any, record map[string]any) []models.AgentEvent {
	params, _ := record["params"].(map[string]any)
	switch method {
	case "item/commandExecution/requestApproval":
		command := stringField(params, "command")
		if utf8.RuneCountInString(command) > maxCommandChars {
			// accept would run what the user never saw: the request is declined, and the user is told why.
			return p.declineWithNotice(id, map[string]any{"decision": decisionDecline}, "codex pidió ejecutar un comando demasiado largo para mostrarlo completo: se rechaza sin ejecutarlo.")
		}
		return p.openDialog(id, appApproval{kind: approvalCommand}, dialogCommandTitle, confirmOf(command))
	case methodFileApp:
		return p.decodeFileChangeRequest(id, params)
	case methodPerms:
		return p.decodePermissionsRequest(id, params)
	case methodUserIn:
		return p.decodeUserInputRequest(id, params)
	default:
		return p.refuseRequest(id, method, "codex pidió una petición que iworkflow no atiende ("+method+"): se rechaza.")
	}
}

// decodeFileChangeRequest lists the files the change writes, and the root codex asks to write in. A change whose files are
// not known, or that does not fit the dialog whole, is declined.
func (p *appServerProtocol) decodeFileChangeRequest(id any, params map[string]any) []models.AgentEvent {
	files := p.fileChanges[stringField(params, "itemId")]
	var lines []string
	if reason := stringField(params, "reason"); reason != "" {
		lines = append(lines, reason)
	}
	lines = append(lines, files...)
	if root := stringField(params, "grantRoot"); root != "" {
		lines = append(lines, "raíz de escritura: "+root)
	}
	text, fits := listing(lines)
	if len(files) == 0 || !fits {
		return p.declineWithNotice(id, map[string]any{"decision": decisionDecline}, "codex pidió modificar archivos que iworkflow no puede mostrar completos: se rechaza sin aplicarlos.")
	}
	return p.openDialog(id, appApproval{kind: approvalFileChange}, dialogFileTitle, confirmOf(text))
}

// decodePermissionsRequest shows the permission profile codex asks for. An accept grants exactly that profile, for the turn;
// a profile with a field the dialog cannot show whole is declined.
func (p *appServerProtocol) decodePermissionsRequest(id any, params map[string]any) []models.AgentEvent {
	profile, _ := params["permissions"].(map[string]any)
	lines, shown := permissionLines(profile)
	if reason := stringField(params, "reason"); reason != "" {
		lines = append([]string{reason}, lines...)
	}
	text, fits := listing(lines)
	if !shown || !fits {
		return p.declineWithNotice(id, map[string]any{"permissions": map[string]any{}, "scope": grantScopeTurn}, "codex pidió permisos que iworkflow no puede mostrar completos: se rechazan sin concederlos.")
	}
	return p.openDialog(id, appApproval{kind: approvalPermissions, requested: profile}, dialogPermissionTitle, confirmOf(text))
}

// permissionLines renders a permission profile as one line per grant, the file system first and the network after. It
// reports false for a profile with a field it cannot show exactly. A null field is absent.
func permissionLines(profile map[string]any) ([]string, bool) {
	for key := range profile {
		if key != "fileSystem" && key != "network" {
			return nil, false
		}
	}
	var lines []string
	if raw := profile["fileSystem"]; raw != nil {
		fs, isObject := raw.(map[string]any)
		fsLines, ok := fileSystemLines(fs)
		if !isObject || !ok {
			return nil, false
		}
		lines = append(lines, fsLines...)
	}
	if raw := profile["network"]; raw != nil {
		network, isObject := raw.(map[string]any)
		netLines, ok := networkLines(network)
		if !isObject || !ok {
			return nil, false
		}
		lines = append(lines, netLines...)
	}
	return lines, len(lines) > 0
}

// fileSystemLines renders the file system grants: the entries, then the legacy read and write paths.
func fileSystemLines(fs map[string]any) ([]string, bool) {
	for key, raw := range fs {
		switch key {
		case "entries", "read", "write":
		case "globScanMaxDepth":
			if raw != nil {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	var lines []string
	if raw := fs["entries"]; raw != nil {
		entries, isList := raw.([]any)
		if !isList {
			return nil, false
		}
		for _, item := range entries {
			line, ok := fileSystemEntryLine(item)
			if !ok {
				return nil, false
			}
			lines = append(lines, line)
		}
	}
	for _, access := range []string{"read", "write"} {
		raw := fs[access]
		if raw == nil {
			continue
		}
		paths, isList := raw.([]any)
		if !isList {
			return nil, false
		}
		for _, item := range paths {
			text, isText := item.(string)
			if !isText || text == "" || strings.ContainsAny(text, "\r\n") {
				return nil, false
			}
			lines = append(lines, access+" "+text)
		}
	}
	return lines, true
}

// fileSystemEntryLine renders one entry as its access and its path. A special path has no plain text and is not shown.
func fileSystemEntryLine(item any) (string, bool) {
	entry, isObject := item.(map[string]any)
	if !isObject || len(entry) != 2 {
		return "", false
	}
	access := stringField(entry, "access")
	if access != "read" && access != "write" && access != "deny" {
		return "", false
	}
	path, isObject := entry["path"].(map[string]any)
	if !isObject || len(path) != 2 {
		return "", false
	}
	var text string
	switch stringField(path, "type") {
	case "path":
		text = stringField(path, "path")
	case "glob_pattern":
		text = stringField(path, "pattern")
	default:
		return "", false
	}
	if text == "" || strings.ContainsAny(text, "\r\n") {
		return "", false
	}
	return access + " " + text, true
}

// networkLines renders the network grant: whether it is allowed.
func networkLines(network map[string]any) ([]string, bool) {
	enabled, isBool := network["enabled"].(bool)
	if !isBool || len(network) != 1 {
		return nil, false
	}
	if enabled {
		return []string{"red: permitida"}, true
	}
	return []string{"red: bloqueada"}, true
}

// decodeUserInputRequest opens the one question codex asks, as a select dialog when it lists options and as an input dialog
// when it does not. A request with several questions, a secret, an "other" answer or text that does not fit is refused.
func (p *appServerProtocol) decodeUserInputRequest(id any, params map[string]any) []models.AgentEvent {
	const refused = "codex pidió una pregunta que iworkflow no puede mostrar completa: se rechaza."
	questions, _ := params["questions"].([]any)
	if len(questions) != 1 {
		return p.refuseRequest(id, methodUserIn, refused)
	}
	question, _ := questions[0].(map[string]any)
	questionID := stringField(question, "id")
	text := stringField(question, "question")
	title := text
	if header := stringField(question, "header"); header != "" {
		title = header + ": " + text
	}
	options, _ := question["options"].([]any)
	secret, _ := question["isSecret"].(bool)
	other, _ := question["isOther"].(bool)
	if questionID == "" || text == "" || secret || utf8.RuneCountInString(title) > maxSummaryChars {
		return p.refuseRequest(id, methodUserIn, refused)
	}
	var kind models.DialogKind = models.InputDialog{}
	if len(options) > 0 {
		if other {
			return p.refuseRequest(id, methodUserIn, refused)
		}
		labels := make([]string, 0, len(options))
		described := make([]string, 0, len(options))
		hasDescription := false
		for _, raw := range options {
			option := asObject(raw)
			label := stringField(option, "label")
			if label == "" {
				return p.refuseRequest(id, methodUserIn, refused)
			}
			labels = append(labels, label)
			if description := stringField(option, "description"); description != "" {
				hasDescription = true
				described = append(described, label+": "+description)
			} else {
				described = append(described, label)
			}
		}
		if hasDescription {
			// The descriptions are shown with the question, whole or not at all. The labels stay the options codex receives as answers.
			listed, fits := listing(described)
			if !fits {
				return p.refuseRequest(id, methodUserIn, refused)
			}
			title += "\n" + listed
		}
		kind = models.SelectDialog{Options: labels}
	}
	return p.openDialog(id, appApproval{kind: approvalUserInput, questionID: questionID}, title, kind)
}

// fileChangeLines renders the files of one file change, one line each: what it does to each one and its path. It returns
// nothing when a file cannot be shown exactly (an unknown kind, or a path with a line break), so the change is declined.
func fileChangeLines(item map[string]any) []string {
	changes, _ := item["changes"].([]any)
	lines := make([]string, 0, len(changes))
	for _, entry := range changes {
		change, _ := entry.(map[string]any)
		path := stringField(change, "path")
		kind, _ := change["kind"].(map[string]any)
		moved := stringField(kind, "move_path")
		if path == "" || strings.ContainsAny(path, "\r\n") || strings.ContainsAny(moved, "\r\n") {
			return nil
		}
		switch stringField(kind, "type") {
		case "add":
			lines = append(lines, "crear "+path)
		case "delete":
			lines = append(lines, "borrar "+path)
		case "update":
			if moved != "" {
				lines = append(lines, "mover "+path+" → "+moved)
			} else {
				lines = append(lines, "modificar "+path)
			}
		default:
			return nil
		}
	}
	return lines
}
