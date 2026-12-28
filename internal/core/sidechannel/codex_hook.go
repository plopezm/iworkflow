package sidechannel

import (
	"io"
)

const (
	// CodexTarget names the program the hook belongs to in the hook command: `side-channel codex --event <name>`.
	CodexTarget = "codex"
	// CodexEventFlag names the flag that carries the codex event of the hook. The event is part of the command, and the
	// events file is not: it is read from the environment (PiEventsEnv, the variable every side channel uses), so the command is the same for every task.
	CodexEventFlag = "--event"
	// CodexPermissionTitle is the title of the dialog a codex permission request opens. Codex answers in its own TUI; the
	// dialog only marks the task as needing attention.
	CodexPermissionTitle = "Codex pide permiso para una acción"
)

// HookCodexArgs returns the arguments of the hook command of one codex event: the hidden subcommand, the target and the
// event. No task data is in them.
func HookCodexArgs(event string) []string {
	return []string{Command, CodexTarget, CodexEventFlag, event}
}

// TranslateCodex maps one codex hook event to the events it reports, in the order they happened, the same way Translate
// maps the claude hooks. A permission request opens a dialog, which the next prompt, stop or tool use closes. An event the
// side channel does not map reports nothing.
func TranslateCodex(event string) []Event {
	closeDialog := Event{Type: "dialog_end", ID: PermissionDialogID}
	switch event {
	case "UserPromptSubmit":
		return []Event{closeDialog, {Type: "agent_start"}}
	case "Stop":
		return []Event{closeDialog, {Type: "agent_settled"}}
	case "PermissionRequest":
		return []Event{{Type: "dialog_start", ID: PermissionDialogID, Kind: "confirm", Title: CodexPermissionTitle}}
	case "PostToolUse":
		return []Event{closeDialog}
	default:
		return nil
	}
}

// RunCodexHook is the hook command of one codex event. The input codex sends on stdin is drained and not read: the event
// is in the arguments. events is the events file of the task, from the environment; empty means no iworkflow task is
// running this codex, and the hook does nothing.
func RunCodexHook(stdin io.Reader, event string, events string) error {
	_, _ = io.Copy(io.Discard, io.LimitReader(stdin, maxPayloadBytes))
	if events == "" {
		return nil
	}
	return appendEvents(TranslateCodex(event), events)
}
