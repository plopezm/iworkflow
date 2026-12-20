package errors

// NodeChatUnsupported refuses a launch in chat for a task that runs on an irelay node. The nodes run the agents of their
// tasks in their terminal UI only, so the task never runs on this PC instead.
func NodeChatUnsupported() Error {
	return Unsupported("los nodos irelay solo ejecutan agentes en modo terminal: cambia el modo del agente a terminal o ejecuta la tarea en este PC")
}

// NodeImagesUnsupported refuses the images of a task that runs on an irelay node: they are files of this PC that the node
// cannot read.
func NodeImagesUnsupported() Error {
	return Unsupported("en un nodo irelay no se pueden adjuntar imágenes a la tarea: quítalas o ejecuta la tarea en este PC")
}

// NodeAgentUnsupported refuses an agent that the nodes cannot run in their terminal UI yet.
func NodeAgentUnsupported() Error {
	return Unsupported("los nodos irelay solo ejecutan Claude Code en modo terminal: elige Claude Code para esta tarea o ejecútala en este PC")
}

// NodeProjectsUnsupported refuses a multi-project task on a node: its repositories are folders of this PC, which the node
// does not hold, and the prompt names them.
func NodeProjectsUnsupported() Error {
	return Unsupported("las tareas de varios proyectos solo se ejecutan en este PC: los nodos irelay no tienen sus carpetas")
}
