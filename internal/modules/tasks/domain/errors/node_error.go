package errors

import "errors"

// ErrInvalidNode means a task names an irelay node that does not exist or is disabled. Nothing is stored for it.
var ErrInvalidNode = errors.New("el nodo elegido no existe o está desactivado")

// ErrNodeNotReady means a task that runs on an irelay node was asked to start, but remote execution is not available
// yet. The task is not run on this PC instead: it stays in backlog.
var ErrNodeNotReady = errors.New("ejecutar la tarea en otro PC todavía no está disponible")
