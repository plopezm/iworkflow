# btw: ask about a task without touching its conversation

> 🇪🇸 [Versión en español](es/btw.md) · [← README](../README.md)

A **btw** question asks about a task's context ("why did you change this file?") without adding anything to the agent's conversation. The answer comes from a read-only fork of the task's session. The agent never sees your question, and the fork is not saved.

> **Only the `claude` runtime supports btw for now.** Other runtimes do not show the entry.

## Quick path

1. Open a task that runs `claude`, in **Chat** mode.
2. Start a btw question with **/btw** in the composer, `Alt`+`B`, or by typing `/btw ` at the start of the message box.
3. Type the question and press `Enter`. The answer streams into a dashed thread below the transcript.
4. Press `Esc` (or **Exit**) to leave btw mode. The thread is discarded.

## Details

| Topic | What happens |
|---|---|
| Entry | The **/btw** button, `Alt`+`B`, or `/btw ` followed by text in the message box (the text after `/btw ` moves to the btw field) |
| Ask | `Enter` sends. `Shift`+`Enter` starts a new line. Empty questions are refused; the limit is 4000 characters |
| Follow-ups | Each question forks the session again with the earlier answered questions of the thread as context: the last 6, answers cut at 2000 characters. Failed answers are not sent as context |
| Leave | `Esc` or **Exit** leaves btw mode and discards the thread. If the composer's `/` or `@` menu is open, the first `Esc` closes the menu |
| Discard | **✕** in the thread header discards the thread and stops any answer still streaming |
| Copy | **Copy** copies the last answer to the clipboard |
| Send to agent… | Copies the last answer into the main message box so you can review it, then leaves btw mode (the thread is discarded). It never sends the message: you press send |
| Agent busy | Works while the agent is running. One answer at a time: while an answer streams, a new question is refused until it ends |
| Isolation | The fork runs with your Claude hooks and slash commands disabled, so nothing you ask is recorded by memory, telemetry or review hooks |
| Token usage | The footer shows `Read-only · N tokens apart` when Claude reports usage. These tokens are not added to the task's conversation |
| Phones | Thread and btw controls are at least 44 px. Use the **/btw** button: `Alt`+`B` needs a keyboard |

## Limits

| Limit | Behaviour |
|---|---|
| Tools | Read, Grep and Glob only. The fork cannot edit files or run commands that write, and it has no MCP servers |
| Memory | Kept in the server's memory. Nothing is written to the database or to the task's events |
| Lost when | You discard the thread, leave btw mode, the task ends (finished, merged, discarded, reset or deleted) or you restart the server. A question about an ended task is refused |
| Not started | A task that has not started has no session to ask about: the question is refused |
| Other runtimes | `gentle-shell`, `pi`, `cursor`, `agy` and the terminal mode hide the entry |

## Checklist

- [ ] I can start a question with the **/btw** button, `Alt`+`B` or `/btw `.
- [ ] I know `Enter` asks and `Shift`+`Enter` adds a line.
- [ ] I know ✕, **Exit**, the end of the task and a server restart all lose the thread.
- [ ] I know **Send to agent…** only fills the message box; I still press send.

## Next step

Learn how the modes differ in [Agent modes: Chat and Terminal](agent-modes.md), or see which runtimes support which capabilities in [Configuration → Agent runtimes](configuration.md#agent-runtimes).
