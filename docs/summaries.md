# Work summaries

> 🇪🇸 [Versión en castellano](es/summaries.md) · [← README](../README.md)

The **Summaries** entry of the sidebar turns the tasks of a period into a short report: one sentence on what each task asked for, one on how it was solved, with a link to its Jira issue or merge request. The report is written as Markdown and can be viewed and downloaded as PDF from the same page.

## Contents

- [Generate a summary](#generate-a-summary)
- [What each entry contains](#what-each-entry-contains)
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
4. Press **Generate summary**. Using an agent is **optional and off by default**, because it uses tokens: the **Describe each task with an agent** switch at the top of the page turns it on. With the switch **off**, each task lists only its original request and no agent runs. With it **on**, an agent reads each task (its original request and the messages its own agent wrote) and writes the two sentences of its entry. It runs once per task, a few at a time, with the default agent settings, so a long list can take several minutes. A counter shows how many are done. You can leave the page: the job keeps running while the server is up. Only one summary is generated at a time.

## What each entry contains

Tasks are grouped by **workspace** (sorted by name; tasks without one come last), finished tasks first. In the PDF, each workspace is a heading and the **completion date** of a finished task sits in a column on its left (*In progress* when it has not finished). The completion date is the last update of the task. Each task has:

- The **task title**.
- **Request**: what was wanted. With the agent on it is one sentence; with it off it is the first line of the original request.
- **Solution**: one sentence saying what was done, written in the language of the request. Only with the agent on.
- A **link**: the Jira issue when the task has one, otherwise the merge/pull request when it has one, otherwise no link.

Nothing is lost when a piece fails: if a link cannot be resolved (for example, no network or no provider token), the entry is written without it. If the agent cannot run, or its answer does not have both sentences, the entry shows the start of the original request and the line *Solution not available*.

Nothing is added to the prompts you send to your task agents: the summary is written afterwards, only from what the task already has.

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
- A task whose folder is missing from disk is left out of the preview, because its summary agent has no folder to run in.
- Only the newest part of the messages of a task (about 8,000 characters) is given to the agent.
