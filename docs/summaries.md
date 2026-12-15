# Work summaries

> 🇪🇸 [Versión en castellano](es/summaries.md) · [← README](../README.md)

The **Summaries** entry of the sidebar turns the tasks of a period into a short report: what each task is about and, roughly, what was implemented.

## How to use it

1. Open **Summaries** and pick two dates. Both days are included.
2. The page lists what the report would cover, in two sections:
   - **Finished tasks**: tasks merged into their base branch.
   - **Tasks in progress**: tasks that were started and have no final state (running, waiting for attention or review, in conflict, failed, interrupted or rate limited). Backlog and discarded tasks are left out.
3. Press **Generate summary**. The agent writes a concise explanation per task, one after another; a progress counter shows how many are done. You can leave the page: the job keeps running while the server is up.
4. The result appears under **Generated summaries**, where you can **View PDF** (shown in the page), **Download PDF** or **Download Markdown**.

A task belongs to a period when it was last updated within it.

## What each entry contains

- The task title and its explanation (based on the original request and the commits of the task).
- A link: the **Jira issue** when the task has one, otherwise the **merge/pull request** when it has one, otherwise no link.
- The explanation uses the key points saved when the task finishes: a short agent run in the task folder that lists 3 to 6 bullets. A task without key points (for example, one finished before this feature) is explained by the agent from its request, as before.
- If the agent cannot explain a task, the entry falls back to the original request, so one failure does not lose the report. If a link cannot be resolved (for example, no network), the entry is written without it.

## Files

Summaries are stored as Markdown in `summaries/` inside the [data folder](configuration.md), named `summary-<from>_<to>.md`; generating the same period again replaces the file. The Markdown is the working format (easy for an agent to read and edit). The PDF is built from it every time it is viewed or downloaded and is never stored.

The PDF uses a built-in font: characters outside Western European alphabets are shown as `?`.
