package env_test

import (
	"os/exec"
	"testing"

	"iworkflow/internal/core/env"
)

// A prompt reaches the agent as one argument: fish reads a backslash inside single quotes, POSIX shells do not.
func TestLoginShellInvocationDeliversEveryArgumentIntactToEachShell(t *testing.T) {
	prompts := []string{"hola\nmundo con 'comillas' y \"dobles\"", `ruta C:\dir\nuevo y fin\`, `it\'s`, "linea1\n\nlinea3 $HOME `x` $(y) *", `a\\b`, "tab\tx; echo hi", "ñandú → emoji 🙂"}
	for _, shell := range []string{"fish", "bash", "zsh"} {
		if _, err := exec.LookPath(shell); err != nil {
			t.Logf("%s is not installed", shell)
			continue
		}
		for _, p := range prompts {
			args := env.LoginShellInvocation("printf", []string{"%s", p}, nil).Args
			out, err := exec.Command(shell, args...).CombinedOutput()
			if string(out) != p {
				t.Errorf("%s: want %q got %q err=%v", shell, p, out, err)
			}
		}
	}
}
