# btw: ask about a task without touching its conversation

> 🇪🇸 [Versión en español](es/btw.md) · [← README](../README.md)

A **btw** question asks about a task's context ("why did you change this file?") without adding anything to the agent's conversation. The answer comes from a read-only fork of the task's session. The agent never sees your question, and the fork is not saved.

Every question and its answer are kept with their task, so you can read them again in **Actions → btw questions**.

> **btw works on the `claude`, `pi` and `gentle-shell` runtimes.** `cursor` and `agy` do not offer btw in the composer, and neither does the terminal mode. A task keeps its questions listed after it finishes or merges; discarding it, resetting it or starting a new session deletes them.

## Quick path

1. Open a task that runs `claude`, `pi` or `gentle-shell`, in **Chat** mode. A task that names no agent runs the default one, and offers btw when that agent does.
2. Start a btw question by typing `/btw ` alone at the start of the message box, or with `Alt`+`B`. The composer has no button for it.
3. Type the question and press `Enter`. The answer streams into a dashed thread below the transcript.
4. Press `Esc` (or **Exit**) to leave btw mode. The thread is discarded; the question stays in the list.
5. To read your questions again, open **Actions → btw questions**. Each question is a card with its status (*Answering*, *Answered* or *Failed*). Press a card to open its answer in a tab of its own.

## Details

| Topic | What happens |
|---|---|
| Entry | `/btw ` typed at the start of the message box (the text after it moves to the btw field), or `Alt`+`B`. The composer has no **/btw** button |
| Ask | `Enter` sends. `Shift`+`Enter` starts a new line. Empty questions are refused; the limit is 4000 characters |
| Follow-ups | Each question forks the session again with the earlier answered questions of the thread as context: the last 6, answers cut at 2000 characters. Failed answers are not sent as context |
| Leave | `Esc` or **Exit** leaves btw mode and discards the thread; the focus returns to the message box. If the composer's `/` or `@` menu is open, the first `Esc` closes the menu |
| Discard | **✕** in the thread header discards the thread and stops any answer still streaming. The question stays in the list; a stopped answer is listed as failed |
| Copy | **Copy** copies the last answer to the clipboard |
| Send to agent… | Copies the last answer into the main message box so you can review it, then leaves btw mode (the thread is discarded). It never sends the message: you press send |
| Questions list | **Actions → btw questions** opens the list of the task as a tab of the panel, newest first. The entry shows how many answers are still being written |
| Ask from the list | The box above the list asks the same way as the composer: `Enter` asks, and an accepted question clears the box. A refused question keeps its text and says why |
| Questions from the composer | A question asked from the composer shows in the list and in the entry's count at once, without reloading |
| Questions from another tab | A question asked from another browser tab of the same task shows in an open list and in the entry's count, without reloading |
| Reset to backlog | Deletes the task's questions, as a discard and a new session do: nothing is kept. A task in backlog asks nothing and offers no list until it starts again |
| Agent busy | Works while the agent is running. One answer at a time: while an answer streams, a new question is refused until it ends |
| Isolation | On `claude` the fork runs with your Claude hooks and slash commands disabled; on `pi` and `gentle-shell` it runs with `-ne -ns` (see Pi extensions). Either way, nothing you ask is recorded by memory, telemetry or review hooks. **Your guard hooks do not apply to the fork either**: a hook that gates or blocks tools does not run there. The read-only guarantee is the tool list (Read, Grep, Glob; or read, grep, find and ls on `pi` and `gentle-shell`), not your hooks |
| Token usage | The footer shows `Read-only · N tokens apart` when the agent reports usage (`claude`, `pi` or `gentle-shell`). These tokens are not added to the task's conversation |
| Phones | Thread and btw controls are at least 44 px. Type `/btw ` in the message box: it is the only composer entry there, and `Alt`+`B` needs a keyboard. The ask box of **Actions → btw questions** works too |

## Limits

| Limit | Behaviour |
|---|---|
| Tools | `claude`: Read, Grep and Glob only. `pi` and `gentle-shell`: read, grep, find and ls only. The fork cannot edit files or run commands that write, and it has no MCP servers |
| Session | The fork resumes the Claude session that the task's main agent reported (its session id, kept with the task), so another Claude session run in the same folder does not change the answer. **New session** and a start mark the session pending: until the new agent reports its own session, questions are refused, so the old session is never forked. A change of session (for example after a compaction) is followed as soon as the agent reports it. A stored session that Claude no longer has is forgotten, and the question is answered from the latest Claude session of the folder. A session that cannot be read refuses the question. A task that never reported a session (one started before this version) forks the latest Claude session of its folder, as before (`claude` only). On `pi` and `gentle-shell` the session is the session file that pi reports when the task starts. The Claude fallbacks do not apply to them: a session file that does not exist (pi writes it after the first message, or it was removed) refuses the question, and the session is kept, so the question is answered once the file exists. A task with no reported session is refused too, since `pi` cannot list the sessions of a folder |
| Thread | The thread (the follow-up context of the composer) is kept in the server's memory. Nothing of it is written to the task's events |
| Thread lost when | You discard the thread, leave btw mode, the task ends (finished, merged, discarded, reset or deleted) or you restart the server. A question about an ended task is refused |
| Questions and answers | Kept in the database with their task. They survive the thread, a restart and the task finishing or merging. **Discarding the task, resetting it to backlog or starting a new session deletes them**, and so does deleting the task, deleting the tasks of a workspace or pruning merged tasks. A question still being answered is stopped before its questions are deleted, and an open list refreshes |
| Interrupted by a restart | A question whose answer was still streaming when the server restarted is listed as failed: *the answer was interrupted by a restart* |
| Not started | A task that has not started has no session to ask about: the question is refused |
| Task that names no agent | It runs the default agent, and offers btw when the agent it was launched with does. A task never started, or run in a terminal, offers none |
| Other runtimes | `cursor` and `agy` offer no btw in the composer, and neither does the terminal mode. The list of a task that ran `claude`, `pi` or `gentle-shell` stays consultable |
| Pi extensions | A fork of `pi` or `gentle-shell` runs with `-ne -ns`: none of your extensions runs in it, so its guard hooks and other extensions do not run either, and nothing it does is recorded by them. Only the extension of the session's provider loads, and only when that provider comes from a package (`claude-bridge`, from `pi-claude-bridge` in the agent folder). Built-in providers load none. `IWF_PI_BTW_EXTENSIONS` replaces that choice |

## Checklist

- [ ] I can start a question by typing `/btw ` in the message box, or with `Alt`+`B`.
- [ ] I know `Enter` asks and `Shift`+`Enter` adds a line.
- [ ] I know ✕, **Exit** and the end of the task lose the thread, but not the questions in **Actions → btw questions**.
- [ ] I know deleting the task deletes its questions too, and so do discarding it, resetting it or starting a new session.
- [ ] I know **Send to agent…** only fills the message box; I still press send.

## Next step

Learn how the modes differ in [Agent modes: Chat and Terminal](agent-modes.md), or see which runtimes support which capabilities in [Configuration → Agent runtimes](configuration.md#agent-runtimes).
