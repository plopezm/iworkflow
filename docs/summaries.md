# Work summaries

> 🇪🇸 [Versión en castellano](es/summaries.md) · [← README](../README.md)

The **Summaries** entry of the sidebar turns the tasks of a period into a short report: what each task is about and, roughly, what was implemented, with a link to its Jira issue or merge request. The report is written as Markdown and can be viewed and downloaded as PDF from the same page.

## Contents

- [Generate a summary](#generate-a-summary)
- [What each entry contains](#what-each-entry-contains)
- [Key points](#key-points)
- [View and download](#view-and-download)
- [Where the files are](#where-the-files-are)
- [Limits](#limits)

## Generate a summary

1. Open **Summaries** in the sidebar.
2. Pick two dates. Both days are included. A task belongs to the period when it was **last updated** within it.
3. The page previews what the report would cover, in two sections:
   - **Finished tasks**: tasks merged into their base branch.
   - **Tasks in progress**: tasks that were started and have no final state: running, waiting for attention or review, in conflict, failed, interrupted or stopped by a usage limit.

   Backlog tasks (never started) and discarded tasks are left out.
4. Press **Generate summary**. The agent writes a concise explanation per task, one after another, and a counter shows how many are done. You can leave the page: the job keeps running while the server is up. Only one summary is generated at a time.

## What each entry contains

- The **task title** and a short explanation (what it is about and what was implemented).
- A **link**: the Jira issue when the task has one, otherwise the merge/pull request when it has one, otherwise no link.

Nothing is lost when a piece fails: if the agent cannot explain a task, the entry uses the original request instead, and if a link cannot be resolved (for example, no network or no provider token), the entry is written without it.

## Key points

When a task **finishes**, a short agent run in the task folder saves its *key points*: 3 to 6 bullets of what was implemented. They are stored with the task and removed with it.

- If a task has key points, the summary uses them as its explanation and does **not** call the agent for it, so the report is fast and costs nothing extra.
- If it has none (the task finished before this feature, was discarded, or the capture failed), the agent explains it from its request and commits when you generate the summary.
- Finishing the task again replaces its key points. If the new capture fails, the old ones are discarded so the summary never describes outdated work.
- Captures run in the background, never delay the finish, and at most two run at the same time; a failure is only written to the log.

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
- The agent runs with your default model and runtime; a task without a folder on disk cannot be explained and falls back to its request.
