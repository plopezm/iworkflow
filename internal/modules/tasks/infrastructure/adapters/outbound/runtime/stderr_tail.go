package runtime

import (
	"fmt"
	"strings"
	"sync"
)

const (
	// stderrTailLines is how many of the last stderr lines of an agent are kept to explain a failed start.
	stderrTailLines = 20
	// stderrLineMax bounds one kept line, so a runaway line cannot fill the notice.
	stderrLineMax = 500
	// exitCommandNotFound and exitNotExecutable are the shell codes of a program that does not exist or cannot run.
	exitCommandNotFound = 127
	exitNotExecutable   = 126
)

// stderrTail keeps the last lines the agent wrote to stderr. The logger writes it, the supervisor reads it after
// the logger finished, and the mutex covers a read that races a slow drain.
type stderrTail struct {
	mu    sync.Mutex
	lines []string
}

// add records one line, dropping the oldest when full. Blank lines carry nothing and are ignored.
func (t *stderrTail) add(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if len(line) > stderrLineMax {
		line = line[:stderrLineMax] + "…"
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.lines) == stderrTailLines {
		t.lines = t.lines[1:]
	}
	t.lines = append(t.lines, line)
}

// text returns the kept lines, one per line.
func (t *stderrTail) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.lines, "\n")
}

// failureMessage explains an agent that ended with a non-zero code: what the code means and what the agent said
// on stderr. It is empty for a clean exit or a kill by signal, which carry no failure of their own.
func failureMessage(program string, code *int32, stderr string) string {
	if code == nil || *code == 0 {
		return ""
	}
	var head string
	switch *code {
	case exitCommandNotFound:
		head = fmt.Sprintf("no se pudo iniciar el agente: no se encontró «%s» en el PATH (código %d)", program, *code)
	case exitNotExecutable:
		head = fmt.Sprintf("no se pudo iniciar el agente: «%s» no se puede ejecutar (código %d)", program, *code)
	default:
		head = fmt.Sprintf("el agente terminó con error (código %d)", *code)
	}
	if stderr == "" {
		return head
	}
	return head + ":\n" + stderr
}
