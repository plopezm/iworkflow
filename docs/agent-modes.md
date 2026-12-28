# Agent modes: Chat and Terminal

> 🇪🇸 [Versión en español](es/agent-modes.md) · [← README](../README.md)

A task always runs the same kind of agent (`gentle-shell`, `pi`, `claude`, `cursor` or `agy`). What the modes change is **how you talk to it** on the task page.

| | Chat | Terminal |
|---|---|---|
| What you see | The agent's transcript (reasoning, tool calls, replies) and a message box | The agent's own TUI inside an xterm terminal, no message box |
| How you talk to the agent | Message box: prompt, *steer* and *follow-up*, attachments, dictation, `@` files and `/` commands | You type straight into the terminal (with a touch key bar on phones) |
| Agent dialogs | Cards with buttons (Yes / No / Cancel) | Whatever the TUI draws |
| Task status | Emitted by the agent protocol | Emitted by a private side channel (running, waiting, needs attention) |
| New session | Available | Not available: a fresh launch needs a first prompt and there is no message box |
| Best for | Phones and easy follow-up of what the agent does | Using the agent's native interface as is |

## Chat (default)

<p align="center">
  <img src="screenshots/agent-modes/task-chat-mode.png" alt="Task in Chat mode: agent transcript, a pending dialog and the message box" width="1000" />
  <br />
  <sub>Task in Chat mode: transcript, an agent dialog waiting for an answer and the message box below.</sub>
</p>

The server talks to the agent over its structured protocol (pi/gentle-shell RPC, Claude stream, ACP for Cursor and agy) and renders the conversation as HTML. It is the most capable mode: messages while the agent works, attached images, voice dictation and one-click dialog answers. The exact capabilities of each runtime are in [Configuration → Agent runtimes](configuration.md#agent-runtimes).

## Terminal

<p align="center">
  <img src="screenshots/agent-modes/task-terminal-mode.png" alt="Task in Terminal mode: a terminal with the agent interface and the key bar below" width="1000" />
  <br />
  <sub>Task in Terminal mode. The picture comes from the e2e suite, which uses a fake agent: in real use the terminal shows the pi, gentle-shell or Claude TUI.</sub>
</p>

The page mounts a terminal session that runs the agent's TUI in the task's worktree. It works with pi, gentle-shell and Claude. Codex reports the same status once you approve its iworkflow hooks in its own review (see [configuration](configuration.md#agent-runtimes)); until then the task works without status events. Even without a structured protocol, the task status stays current through a private side channel, so the board and the *Needs attention* list work the same way.

What carries over from chat: related projects are handed to the agent, memory and CPU limits apply, and images of the first prompt reach the agent as private files. Details and known limits are in [Configuration → Default agent mode](configuration.md#default-agent-mode).

## Choosing the mode

1. **Default for every new task:** **Settings → General → Terminal → Default agent mode**. It saves as soon as the select changes. The app asks once the first time it is opened.
2. **Per task:** the **Agent mode** field of the task form offers *Default (from settings)*, *Chat* and *Terminal*. A task left on *Default* follows the global setting; with *Chat* or *Terminal* it keeps its mode whatever the setting becomes.

<p align="center">
  <img src="screenshots/agent-modes/settings-default-agent-mode.png" alt="Settings, Terminal tab, Default agent mode card with Terminal selected" width="1000" />
  <br />
  <sub>Settings → General → Terminal → Default agent mode.</sub>
</p>

> A task that has not started has no session yet, so its page shows the same area in both modes; the mode shows once it starts.

## Regenerate the pictures

They come from the Go-mode e2e suites (`end2end/go/agent_view_mode.e2e.cjs` and `end2end/go/default_agent_mode.e2e.cjs`), which use fake agents and no model:

```bash
SMOKE_DEVICE_SCALE=1.5 IWF_E2E_RUN_DIR=/tmp/shots end2end/go/run_go.sh agent_view_mode
```

The pictures land in `/tmp/shots/screenshots`. Copy the ones that changed into `docs/screenshots/agent-modes/`: `02-task-in-chat-mode.png` → `task-chat-mode.png`, `06-terminal-task-idle-after-side-channel.png` → `task-terminal-mode.png` and `03-settings-terminal.png` → `settings-default-agent-mode.png`. The runner requirements are in `end2end/go/README.md`.
