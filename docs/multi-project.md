# Multi-project tasks

> 🇪🇸 [Versión en castellano](es/multi-project.md) · [← README](../README.md)

One task, several repositories. Use it when a single change spans more than one project: an API and its client, a library and the app that uses it, a backend and its infrastructure repo.

## When to use it

| You want to… | Use |
|---|---|
| Change one project | A normal task. Nothing here applies. |
| Let the agent **read** other projects for context (`@` completion, reading code) | A normal task with *Related projects*, or a project added as **Read only**. |
| Let the agent **edit** several projects in one go | A multi-project task: add the other projects in **Edit** mode. |

## Create one in three steps

1. On the create screen, pick the workspace. It becomes the **main project**.
2. Press **Add projects**. A picker with a filter opens (it works with many workspaces). Tick each project as **Read only** or **Edit**.
3. For every **Edit** project, choose its own **Base branch of <project>**. Then create or start the task.

<p align="center">
  <img src="screenshots/multi-project/multi-04-two-chosen.png" alt="Create screen with the main project and two chosen projects, each with its mode and base branch" width="1000" />
  <br />
  <sub>The main project plus two chosen projects: the form only lists what you picked.</sub>
</p>

## What happens when it starts

```text
<task container folder>/            <- the agent runs here (not a git repo)
├── api/        git worktree of "api"      branch iwf/<task>   (main project)
├── client/     git worktree of "client"   branch iwf/<task>
└── infra/      git worktree of "infra"    branch iwf/<task>
```

- A **container folder** is created with one **git worktree per edited project**, each on the same task branch, cut from that project's own base branch.
- The agent starts in the container, so it sees every project side by side. Chat and Terminal modes both work.
- Read-only projects are not checked out: the agent can read them, it cannot change them.

## Review, finish and merge

- **Diff**: one tab per repository. Open the diff and switch tabs to review each project separately.
- **Finish**: commits every repository of the task.
- **Merge**: each repository is merged into **its own base branch**, one after another.
  - If one repository conflicts, the rest are not touched and the task stays in *conflict*. Resolve it and merge again: repositories already merged are skipped.
  - Only when every repository is merged are the worktrees removed.
- **Discard / Reset** act on the whole container.

## Git, merge requests and Jira

- **Git**: each project keeps its own history. The task creates the same branch name in every repository; nothing is shared between them.
- **GitLab / GitHub**: when a merge request is already open on the provider for a repository, it is merged there first and the local merge is skipped for that repository. See [Integrations](integrations.md#gitlab-and-github-integration).
- **Jira**: the issue is linked to the **task**, not to each repository. Converting an issue to a task offers *Related projects* (read only); to edit several projects, create the task from the create screen. See [Jira integration](integrations.md#jira-integration-server--data-center).

## Good to know

- Which projects are edited **cannot be changed** after the task is created. Create a new task if you need another one.
- Hooks run in the container folder; see [Task hooks](workspace.md#task-hooks) to act on one project.
- Single-project tasks behave exactly as before.

<p align="center">
  <img src="screenshots/multi-project/multi-07-diff-tabs.png" alt="Diff view of a multi-project task with one tab per repository" width="1000" />
  <br />
  <sub>The diff of a multi-project task: one tab per repository.</sub>
</p>

Related: [Workspace, board and lifecycle](workspace.md) · [Integrations](integrations.md) · [Getting started](getting-started.md)
