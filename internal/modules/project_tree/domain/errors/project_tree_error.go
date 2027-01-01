// Package errors holds the business errors of the project_tree module.
//
// The messages are the Spanish texts of the Rust version and are kept byte-for-byte: parity
// requires the same text, and the Rust app never translated them.
package errors

// Error is a business failure. Two errors are equal when they have the same kind and detail, so
// tests can compare them directly, and errors.Is matches any error of the same kind.
type Error struct {
	kind   kind
	detail string
}

type kind uint8

const (
	kindWorkspaceNotFound kind = iota + 1
	kindInvalidPath
	kindPathNotFound
	kindNotADirectory
	kindNotAFile
	kindFileTooLarge
	kindNotText
	kindPathOutsideRoot
	kindEmptyCommitMessage
	kindCommitFailed
	kindIO
	kindWorkspaceLookup
	kindInvalidSearch
	kindInvalidRequest
	kindRemoteReadOnly
	kindRemoteChangesTruncated
	kindFileConflict
	kindNodeNeedsUpdate
	kindNodeOffline
)

// Error returns the message shown to the user.
func (e Error) Error() string {
	switch e.kind {
	case kindWorkspaceNotFound:
		return "el workspace no existe"
	case kindInvalidPath:
		return "ruta inválida: " + e.detail
	case kindPathNotFound:
		return "la ruta no existe: " + e.detail
	case kindNotADirectory:
		return "la ruta no es un directorio: " + e.detail
	case kindNotAFile:
		return "la ruta no es un fichero: " + e.detail
	case kindFileTooLarge:
		return "el fichero supera el tamaño máximo editable: " + e.detail
	case kindNotText:
		return "el fichero no es texto UTF-8: " + e.detail
	case kindPathOutsideRoot:
		return "la ruta queda fuera del proyecto: " + e.detail
	case kindEmptyCommitMessage:
		return "el mensaje del commit no puede estar vacío"
	case kindCommitFailed:
		return "no se pudo hacer commit: " + e.detail
	case kindIO:
		return "error de lectura del directorio: " + e.detail
	case kindWorkspaceLookup:
		return "error al buscar el workspace: " + e.detail
	case kindInvalidSearch:
		return "búsqueda inválida: " + e.detail
	case kindInvalidRequest:
		return "petición inválida: " + e.detail
	case kindRemoteReadOnly:
		return "la tarea corre en un nodo remoto: sus cambios de git solo los hace el agente del nodo"
	case kindRemoteChangesTruncated:
		return "el worktree del nodo tiene demasiados cambios para listarlos todos"
	case kindFileConflict:
		return "el fichero cambió después de abrir el editor"
	case kindNodeNeedsUpdate:
		return "el nodo irelay de esta tarea es una versión anterior y necesita actualizarse"
	case kindNodeOffline:
		return "el nodo no respondió o no está disponible"
	default:
		return e.detail
	}
}

// Detail is the detail the error carries. A file conflict carries the version of the file on disk.
func (e Error) Detail() string { return e.detail }

// Is matches any error of the same kind, whatever its detail.
func (e Error) Is(target error) bool {
	other, ok := target.(Error)
	return ok && other.kind == e.kind
}

// WorkspaceNotFound reports that the scope does not resolve to a workspace or task.
func WorkspaceNotFound() Error { return Error{kind: kindWorkspaceNotFound} }

// InvalidPath reports a relative path that is absolute, empty or has `.`/`..` segments.
func InvalidPath(path string) Error { return Error{kind: kindInvalidPath, detail: path} }

// PathNotFound reports a path that does not exist inside the project.
func PathNotFound(path string) Error { return Error{kind: kindPathNotFound, detail: path} }

// NotADirectory reports a path that exists but is not a directory.
func NotADirectory(path string) Error { return Error{kind: kindNotADirectory, detail: path} }

// NotAFile reports a path that exists but is not a regular file.
func NotAFile(path string) Error { return Error{kind: kindNotAFile, detail: path} }

// FileTooLarge reports a file above the editable size limit.
func FileTooLarge(path string) Error { return Error{kind: kindFileTooLarge, detail: path} }

// NotText reports a file whose content is not valid UTF-8.
func NotText(path string) Error { return Error{kind: kindNotText, detail: path} }

// PathOutsideRoot reports a path that resolves (through symlinks) outside the project root.
func PathOutsideRoot(path string) Error { return Error{kind: kindPathOutsideRoot, detail: path} }

// EmptyCommitMessage reports a commit whose message is blank after trimming.
func EmptyCommitMessage() Error { return Error{kind: kindEmptyCommitMessage} }

// CommitFailed reports a git commit that did not happen, with git's reason.
func CommitFailed(reason string) Error { return Error{kind: kindCommitFailed, detail: reason} }

// IO reports a filesystem or git process failure.
func IO(detail string) Error { return Error{kind: kindIO, detail: detail} }

// WorkspaceLookup reports a failure while looking the workspace or task up.
func WorkspaceLookup(detail string) Error { return Error{kind: kindWorkspaceLookup, detail: detail} }

// InvalidSearch reports a content search whose text is empty or is not a valid regular expression.
func InvalidSearch(detail string) Error { return Error{kind: kindInvalidSearch, detail: detail} }

// InvalidRequest reports a request whose value breaks its rules, such as a navigation name of several words or a line below
// one. The text is shown to the user.
func InvalidRequest(detail string) Error { return Error{kind: kindInvalidRequest, detail: detail} }

// RemoteReadOnly reports a git change asked for a task whose worktree lives on an irelay node. Only the agent on the node
// makes git changes there (v1), so the master refuses stages, commits and discards instead of running them on this PC. A
// save of a file is not refused: it is sent to the node. The inbound adapter shows it in the language of the request.
func RemoteReadOnly() Error { return Error{kind: kindRemoteReadOnly} }

// RemoteChangesTruncated reports that the changes of a task on an irelay node were cut: the node holds more changed paths
// than one listing carries. The panel shows this refusal instead of a list that looks complete. The inbound adapter shows it
// in the language of the request.
func RemoteChangesTruncated() Error { return Error{kind: kindRemoteChangesTruncated} }

// FileConflict reports a save refused because the file changed after the editor loaded it. version is the version of the
// file on disk, which the editor offers to overwrite. The message does not show it.
func FileConflict(version string) Error { return Error{kind: kindFileConflict, detail: version} }

// NodeNeedsUpdate reports that the irelay node of a task does not serve a route this PC asks for: it is an older build. The
// inbound adapter shows it in the language of the request, and asks the user to update the node.
func NodeNeedsUpdate() Error { return Error{kind: kindNodeNeedsUpdate} }

// NodeOffline reports that the irelay node of a task cannot be reached, or is disabled or unknown. A search over the projects
// of a task reports it per project, so the rest of the results still show.
func NodeOffline() Error { return Error{kind: kindNodeOffline} }
