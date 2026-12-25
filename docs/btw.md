# btw: ask about a task without touching its conversation

> 🇪🇸 [Versión en español](es/btw.md) · [← README](../README.md)

A **btw** question asks about a task's context ("why did you change this file?") without adding anything to the agent's conversation. The answer comes from a read-only fork of the task's session. The agent never sees your question, and the fork is not saved.

Each btw question opens in **its own window**, a tab of the panel. A window is a **conversation**: you can keep asking in it, and every follow-up and its answer appear below in the same window. Questions and answers are stored with their task, so you can read them again in **Actions → btw questions**, also after restarting the server.

> **btw works on the `claude`, `pi` and `gentle-shell` runtimes.** `cursor` and `agy` do not offer btw in the composer, and neither does the terminal mode. A task keeps its conversations listed after it finishes or merges; discarding it, resetting it or starting a new session deletes them.

## Quick path

1. Open a task that runs `claude`, `pi` or `gentle-shell`, in **Chat** mode. A task that names no agent runs the default one, and offers btw when that agent does.
2. Start a btw question by typing `/btw ` alone at the start of the message box, or with `Alt`+`B`. The composer has no button for it.
3. Type the question and press `Enter`. The question opens in its own window, and the answer streams into it.
4. To keep asking, type in the box at the bottom of the window and press `Enter`. The follow-up and its answer appear below the earlier turns of the same window.
5. Press `Esc` (or **Exit**) to leave btw mode. Leaving cancels nothing: the answers go on in their windows.
6. To read your conversations again, open **Actions → btw questions**. Each conversation is a card with its first question and the status of its newest turn (*Answering*, *Answered* or *Failed*). Press a card to open its window.

## Details

| Topic | What happens |
|---|---|
| Entry | `/btw ` typed at the start of the message box (the text after it moves to the btw field), or `Alt`+`B`. The composer has no **/btw** button |
| Ask | `Enter` sends. `Shift`+`Enter` starts a new line. Empty questions are refused; the limit is 4000 characters. An accepted question starts a new conversation with its own window |
| Window | One window per conversation, named by its first question. Its turns appear oldest first. The window stays at the same address for as long as the conversation lives |
| Follow-ups | The box at the bottom of a window asks a follow-up in that conversation. Its answer appears below the earlier turns of the window. Only the box of a window that the task takes btw questions for is offered |
| Context | A follow-up forks the session with the answered turns of its own conversation, read from storage: the last 6, answers cut at 2000 characters. A question that starts a conversation carries no earlier turns, and no other conversation's turns reach its fork. Failed turns are not sent as context |
| Leave | `Esc` or **Exit** leaves btw mode; the focus returns to the message box. If the composer's `/` or `@` menu is open, the first `Esc` closes the menu |
| Refusals | A refused question (busy, not runnable, too long, and so on) shows its reason in the window, under the box, and keeps the text you typed. Nothing is stored or forked for it |
| Questions list | **Actions → btw questions** opens the list of the task as a tab of the panel, one card per conversation, newest first. The entry shows how many answers are still being written |
| Ask from the list | The box above the list asks a new conversation, the same as the composer. `Enter` asks, and an accepted question clears the box. A refused question keeps its text and says why |
| Questions from another tab | A question asked from another browser tab of the same task shows in an open list and in the entry's count, without reloading |
| Live updates | A window refreshes while its answer streams, and the text you are typing in its box is not touched by the refresh |
| Reset to backlog | Deletes the task's conversations, as a discard and a new session do: nothing is kept. A task in backlog asks nothing and offers no list until it starts again |
| Agent busy | Works while the agent is running. One answer at a time for the task: while one streams, a new question or follow-up is refused until it ends |
| Isolation | On `claude` the fork runs with your Claude hooks and slash commands disabled; on `pi` and `gentle-shell` it runs with `-ne -ns` (see Pi extensions). Either way, nothing you ask is recorded by memory, telemetry or review hooks. **Your guard hooks do not apply to the fork either**: a hook that gates or blocks tools does not run there. The read-only guarantee is the tool list (Read, Grep, Glob; or read, grep, find and ls on `pi` and `gentle-shell`), not your hooks |
| Token usage | The footer shows `Read-only · N tokens apart` when the agent reports usage (`claude`, `pi` or `gentle-shell`). These tokens are not added to the task's conversation |
| Phones | Btw controls are at least 44 px. Type `/btw ` in the message box: it is the only composer entry there, and `Alt`+`B` needs a keyboard. The ask box of **Actions → btw questions** and the box of each window work too |

## Limits

| Limit | Behaviour |
|---|---|
| Tools | `claude`: Read, Grep and Glob only. `pi` and `gentle-shell`: read, grep, find and ls only. The fork cannot edit files or run commands that write, and it has no MCP servers |
| Session | The fork resumes the Claude session that the task's main agent reported (its session id, kept with the task), so another Claude session run in the same folder does not change the answer. **New session** and a start mark the session pending: until the new agent reports its own session, questions are refused, so the old session is never forked. A change of session (for example after a compaction) is followed as soon as the agent reports it. A stored session that Claude no longer has is forgotten, and the question is answered from the latest Claude session of the folder. A session that cannot be read refuses the question. A task that never reported a session (one started before this version) forks the latest Claude session of its folder, as before (`claude` only). On `pi` and `gentle-shell` the session is the session file that pi reports when the task starts. The Claude fallbacks do not apply to them: a session file that does not exist (pi writes it after the first message, or it was removed) refuses the question, and the session is kept, so the question is answered once the file exists. A task with no reported session is refused too, since `pi` cannot list the sessions of a folder |
| Conversations | Kept in the database with their task: each turn (question, answer or failure) is stored when it is asked and when it ends. They survive a restart and the task finishing or merging. A follow-up after a restart carries the same context as before it, because it is read from storage. **Discarding the task, resetting it to backlog or starting a new session deletes them**, and so does deleting the task, deleting the tasks of a workspace or pruning merged tasks. A question still being answered is stopped before its conversations are deleted, and an open list refreshes |
| Interrupted by a restart | A turn whose answer was still streaming when the server restarted is listed as failed: *the answer was interrupted by a restart* |
| Not started | A task that has not started has no session to ask about: the question is refused |
| Ended task | A finished, merged or discarded task keeps its conversations to read, but asks nothing new |
| Task that names no agent | It runs the default agent, and offers btw when the agent it was launched with does. A task never started, or run in a terminal, offers none |
| Other runtimes | `cursor` and `agy` offer no btw in the composer, and neither does the terminal mode. The conversations of a task that ran `claude`, `pi` or `gentle-shell` stay consultable |
| Pi extensions | A fork of `pi` or `gentle-shell` runs with `-ne -ns`: none of your extensions runs in it, so its guard hooks and other extensions do not run either, and nothing it does is recorded by them. Only the extension of the session's provider loads, and only when that provider comes from a package (`claude-bridge`, from `pi-claude-bridge` in the agent folder). Built-in providers load none. `IWF_PI_BTW_EXTENSIONS` replaces that choice |

## Checklist

- [ ] I can start a question by typing `/btw ` in the message box, or with `Alt`+`B`.
- [ ] I know each question opens its own window, and that its box asks follow-ups in the same window.
- [ ] I know a new question from the composer or the list starts a new conversation, with no earlier context.
- [ ] I know the conversations stay after a restart, and that discarding, resetting or starting a new session deletes them, and so does deleting the task.

## Next step

Learn how the modes differ in [Agent modes: Chat and Terminal](agent-modes.md), or see which runtimes support which capabilities in [Configuration → Agent runtimes](configuration.md#agent-runtimes).
