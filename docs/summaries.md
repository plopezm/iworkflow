# Work summaries

> 🇪🇸 [Versión en castellano](es/summaries.md) · [← README](../README.md)

The **Summaries** entry of the sidebar turns the tasks of a period into a short report: what each task is about and, roughly, what was implemented, with a link to its Jira issue or merge request. The report is written as Markdown and can be viewed and downloaded as PDF from the same page.

## Contents

- [Generate a summary](#generate-a-summary)
- [What each entry contains](#what-each-entry-contains)
- [Notes of a task](#notes-of-a-task)
- [Key points](#key-points)
- [View and download](#view-and-download)
- [Where the files are](#where-the-files-are)
- [Limits](#limits)

## Generate a summary

1. Open **Summaries** in the sidebar.
2. Pick two dates (they start on the current week, Monday to Friday). Both days are included. A task belongs to the period when it was **last updated** within it.
3. The page previews what the report would cover, in two sections:
   - **Finished tasks**: tasks merged into their base branch.
   - **Tasks in progress**: tasks that were started and have no final state: running, waiting for attention or review, in conflict, failed, interrupted or stopped by a usage limit.

   Backlog tasks (never started) and discarded tasks are left out.
4. Press **Generate summary**. With the summary block switch **off** (the default), every task is described only from its original request: no AI is involved. With the switch **on**, each task is described from the notes the agent wrote in its last message when it has some, and from its original request otherwise. No agent runs when generating in either case, so it costs no tokens. A counter shows how many are done. You can leave the page: the job keeps running while the server is up. Only one summary is generated at a time.

## What each entry contains

- The **task title** and a short explanation (what it is about and what was implemented).
- A **link**: the Jira issue when the task has one, otherwise the merge/pull request when it has one, otherwise no link.

Nothing is lost when a piece fails: if a link cannot be resolved (for example, no network or no provider token), the entry is written without it.

## Notes of a task

Click a task in either list to open its **notes** in a new tab, titled with the task title. The tab shows the task's status and last update, then its saved notes (the key points described below), one bullet per line. The tab only reads: no agent runs and nothing is changed.

- A task that has no saved notes says so, explains that notes are only saved when the summary block switch is on and the agent ends its last message with the summary block, and shows the original request of the task as the fallback (the first 1,200 characters).
- The rows are links, so they can also be reached with the keyboard.

## Key points

Each *key point* is a bullet of what a task implemented: the summary uses them as the explanation of the task. They come from the agent's own messages, so no extra agent run is needed:

- The first prompt of a task, and every message you send to its agent, ends with a short instruction asking the agent to close its final message with a block of 3 to 6 one-line bullets, written in the language of your request. Those few tokens are the whole cost.
- When the task **finishes**, the newest agent message that has such a block is read from the saved history of the task, and its bullets are stored as the key points. They are stored with the task and removed with it.

The switch **Capture a summary from the agent's last message** at the top of the Summaries page turns this on and off. It is **off by default**: until you turn it on, no instruction is added and no notes are saved. While it is off, new prompts get no instruction and a finish saves no key points.

- While the switch is on and a task has key points, the summary uses them as its explanation. While it is off, stored key points are ignored and every summary uses the original request, even for tasks whose notes were saved earlier.
- If it has none, the summary uses the original request of the task. That happens when the task finished before this feature, the switch was off, the agent ignored the instruction, the task ran in terminal mode, or it has no saved messages. Generating a summary never calls the agent.
- Finishing the task again replaces its key points. If the newest agent message has no block, the old points are discarded so the summary never describes outdated work.
- Captures run in the background, never delay the finish, and at most two run at the same time; a failure is only written to the log.
- Messages typed directly in the terminal of a terminal-mode task do not get the instruction.

## View and download

Under **Generated summaries**, each file offers:

- **View PDF**: shows the PDF in the page.
- **Download PDF** and **Download Markdown**.

The Markdown is the working format (easy to read, edit and hand to an agent). The PDF is built from it every time it is viewed or downloaded and is never stored.

## Where the files are

Summaries are Markdown files in `summaries/` inside the [data folder](configuration.md#data-folder), named `summary-<from>_<to>.md`. Generating the same period again replaces the file. Moving the data folder moves them too.

## Limits

- The PDF uses a built-in font: characters outside Western European alphabets (for example Chinese) are shown as `?`.
- Merged tasks are cleaned up from the board after a week, so a period older than that no longer lists them.
- A task whose folder is missing from disk is left out of the preview, even though no agent is needed to summarize it.
