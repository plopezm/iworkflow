package errors

// NodeChatUnsupported refuses a launch in chat for a task that runs on an irelay node. The nodes run the agents of their
// tasks in their terminal UI only, so the task never runs on this PC instead.
func NodeChatUnsupported() Error {
	return Unsupported("los nodos irelay solo ejecutan agentes en modo terminal: cambia el modo del agente a terminal o ejecuta la tarea en este PC")
}

// NodeImagesUnsupported refuses the attachments of a task that runs on an irelay node: they are files of this PC that the node
// cannot read.
func NodeImagesUnsupported() Error {
	return Unsupported("en un nodo irelay no se pueden adjuntar archivos a la tarea: quítalos o ejecuta la tarea en este PC")
}

// NodeAgentUnsupported refuses an agent that the nodes cannot run in their terminal UI: the nodes run Claude Code, pi and
// gentle-shell, and cursor and agy are refused there.
func NodeAgentUnsupported() Error {
	return Unsupported("los nodos irelay solo ejecutan Claude Code, pi y gentle-shell en modo terminal: elige uno de ellos para esta tarea o ejecútala en este PC")
}

// NodeBtwUnsupported refuses a btw question for a task that runs on an irelay node. The fork would run on this PC, in a
// worktree that is on the node, so the question is refused before anything forks or is stored.
func NodeBtwUnsupported() Error {
	return Unsupported("las preguntas btw no se ejecutan en una tarea de un nodo irelay: el proceso correría en este PC, no en el nodo")
}

// NodeRelatedUnsupported refuses a task with related projects on a node: their folders are on this PC, which the node does
// not hold. A start on the node would drop them, so the task is refused before it is claimed.
func NodeRelatedUnsupported() Error {
	return Unsupported("las tareas con proyectos relacionados solo se ejecutan en este PC: sus carpetas no están en el nodo")
}

// NodeBaseRefreshFailed means the base of a task that runs on an irelay node could not be refreshed from its remote: the
// remote did not answer, timed out or refused access. The base may well exist, so this is not a missing base. Nothing is
// used in its place: a stale remote-tracking copy is never sent. detail is the remote and the branch ("origin/main"); the
// git output stays out of the error, because it can carry a URL, and goes to the log instead.
func NodeBaseRefreshFailed(detail string) Error {
	return Error{kind: kindNodeBaseRefresh, detail: detail}
}

// NodeProjectsUnsupported refuses a multi-project task on a node: its repositories are folders of this PC, which the node
// does not hold, and the prompt names them.
func NodeProjectsUnsupported() Error {
	return Unsupported("las tareas de varios proyectos solo se ejecutan en este PC: los nodos irelay no tienen sus carpetas")
}

// NodeResultNotSynced means the result of a task that ran on an irelay node has not reached this PC yet, so the operation
// that needs it (diff, merge, pin) cannot run. It is retryable: the sync brings the result when the node is reachable. It
// matches ErrNodeNotReady when wrapped with it: fmt.Errorf("%w: %w", ErrNodeNotReady, NodeResultNotSynced()).
func NodeResultNotSynced() Error { return Error{kind: kindNodeResultNotSynced} }

// NodeProgramMissing refuses a start whose agent program the node does not have: it is not on the node's PATH and has no
// operator override. program is the name the node was asked for. The task stays in backlog.
func NodeProgramMissing(program string) Error {
	return Error{kind: kindNodeProgramMissing, detail: program}
}

// NodeProgramsUnknown refuses an agent on a node that predates the capability route: that node does not say which agents it
// runs, and only Claude Code is trusted on such a node. The task stays in backlog.
func NodeProgramsUnknown() Error { return Error{kind: kindNodeProgramsUnknown} }

// NodeBaseNotSendable means this PC cannot pack the base of a task to send it to its node: the bundler or the transfer
// is not composed. The start fails with the task still in backlog. It matches ErrNodeNotReady when wrapped with it.
func NodeBaseNotSendable() Error { return Error{kind: kindNodeBaseNotSendable} }
