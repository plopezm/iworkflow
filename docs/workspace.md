# Workspace, board and task lifecycle

> 🇪🇸 [Versión en castellano](es/workspace.md) · [← README](../README.md)

The interface is an IDE-like workspace: every screen (board, task, diff, terminal, settings, files…) opens as a **tab** inside groups you can split by dragging. Tabs can be reordered by dragging them within their bar, moved to another group or dropped into a new split.

- **File explorer and editor** (with syntax highlighting) over a workspace or over a task's worktree. In the task panel: **Review → Explore files**.
- **Search and open files from a running task:** press **Shift** twice quickly (or the **⌕ Search** button in the task header) to open the search window. It searches the task's worktree and its related projects, grouped by project, and the filters are **All**, **Files** (names and paths, matched approximately), **Content**, **Symbols** (through codegraph when the project has it, otherwise a light index of its own) and **Actions** (*Changes*, *Open with*, *Terminal*). **Tab** / **Shift+Tab** change the filter, the arrow keys move through the results, **Enter** opens the selected one and **Esc** closes the window; a preview shows the lines around the hit. A file opens in a tab of a panel beside the agent, and the tabs and the width of that panel are kept per task. The task panel folds away while files are open. Saving a file creates a commit on the task branch. When the agent changes an open file and you have no unsaved edits, the editor reloads by itself; with unsaved edits, a warning appears and nothing is overwritten until you choose. On a narrow screen the panel fills the screen and a **Back** button returns to the task.
- Modified, added, untracked, deleted or conflicted files and folders are colored according to `git status`.
- While you edit, the left gutter marks added, modified and deleted lines against `HEAD` (as in VS Code).
- When **editing a task**, the CPU and memory limits live under *Advanced options*.
- **Related projects:** the edit task screen lists the other workspaces under *Related projects*, and the create screen offers the same choice as *Read only* in *Add projects* (see below). A task keeps the ones you tick; when its agent starts it is told their paths and not to modify them, may read their files, and, when present, query each project's codegraph (`.codegraph/`) and its engram memory (only if `engram` is installed). Claude also gets the folders through `--add-dir`, and its edit tools (`Edit`, `Write`, `NotebookEdit`) are denied inside them. Shell commands are not sandboxed, so this is not a hard guarantee. Typing `@` in the prompt completes files of the current project and of the ticked ones, written as `@<project>:<path>` (spaces in the project name become dashes).
- **Multi-project tasks:** a task can edit several projects at once. On the create screen the workspace you pick is the *main project*, and *Add projects* opens a picker with a filter (it scales to many workspaces). In it, each project is added in one of two modes: *Read only* (a related project: the agent reads it) or *Edit* (the agent also modifies it, in its own folder and its own branch). Only the chosen projects show in the form, and each *Edit* project has its own *Base branch of <project>*. Starting the task creates a container folder with one git worktree per edited project, on the same task branch; the agent runs in the container, and the diff view shows one tab per repository. Finishing commits every repository, and merging integrates each one into its own base branch (a conflict in one repository stops the others and leaves the task in conflict, so you can resolve it and retry; when a merge request is open on the provider for a repository, it is merged there first). Which projects are edited cannot be changed after the task is created. Single-project tasks work as before. Full guide: [Multi-project tasks](multi-project.md).

## Workspace board

Each workspace has its own **board**: a canvas of task nodes joined by arrows (`/board/<workspace>`; `/` opens the first workspace by name). Clicking a workspace in the sidebar opens its board, and the workspace chips at the top of the board switch between workspaces. The sidebar item menu keeps **View files** (the project tree), **Open terminal** and **Manage workspaces**, and adds **Pin** / **Unpin** (see below).

## Sidebar: groups, pinned workspaces and filter

The Workspaces section of the Home sidebar can get long, so it can be organized:

- **Groups:** the **+** next to *Workspaces* creates a group: a dialog asks for its name (OK / Cancel; Escape cancels). A group is a collapsible block with its name, color and workspace count; one level only, no nested groups. Its **▾/▸** header toggles it open or closed, and the state is kept by the server, so it survives reloads. Its **…** menu renames it, opens the groups screen (**Manage groups**) or deletes it. Deleting a group keeps its workspaces: they go back to the ungrouped list. Ungrouped workspaces are listed below the groups.
- **Groups screens:** groups have their own screens under **Workspaces**, with a breadcrumb (*Workspaces > Groups > Family*). The **Groups** button on the **Workspaces** screen opens the list: one line per group with its color, name and workspace count, and a form to **Create group**. **Open** shows one group: you edit its name and color in place (each change is saved as you make it), see its workspaces, pinned ones included, each with **Remove from group**, and can **Delete group**, which keeps its workspaces as ungrouped. A group never assigns workspaces: you put a workspace in a group from its own **Edit** screen, with the **Group** selector, and each row of the **Workspaces** list shows its group. Colors and assignments are edited only there: the sidebar menus no longer offer them.
- **Attention:** a collapsed group shows a dot when one of its workspaces has a task that needs you.
- **Pinned:** **Pin** in a workspace's **…** menu lists it in a *Pinned* block above the groups. A pinned workspace appears only there, not inside its group, but it stays a member of its group on the groups screen.
- **Filter:** a search icon to the right of the Workspaces title, next to the + that creates a group, opens the search box; it is closed by default. The box narrows the list by name or branch. The icon closes it while it is empty (Escape does too), and a search with text stays open until the text is cleared. Groups with no match are hidden, and the groups that match open to show them, without changing their saved open/closed state (their toggle is disabled while the filter is active). When nothing matches, the sidebar says so.

- **Dependency graph:** drag from a node's right port onto another task to make it wait for the first one. Select an arrow to delete it. Self-references, duplicates, cycles, arrows across workspaces and arrows into a task that is no longer in *To do* are rejected with a message.
- **Merge trigger:** a task with predecessors starts on its own, on its configured base branch, once **all** of them are `merged`. A *To do* task without predecessors is started manually with **Start**. Arrows are drawn muted while the predecessor is pending, with a flowing dashed line while it works, and solid green once it is merged. (Edge conditions are not implemented yet; the model leaves room for them.)
- **Nested and parallel tasks:** *Add next task* creates a task that depends on the selected one; *Add parallel task* creates one with the same predecessors. Both are created in *To do*.
- **Canvas:** drag the background to pan, use the wheel to zoom and **Fit view** to frame everything. Node positions are saved; tasks without a saved position are laid out automatically in layers.
- **Loose tasks panel:** on the left, tasks with no arrows and no saved position (every task made with *New task* starts here) are listed with their usual actions (Start, Edit, Delete, Open, Merge…), so they can run standalone without any chain. Drag a card onto the canvas, or press **Add to graph**, to make it a node; *Add next / parallel task* tasks go straight into the graph. **Remove from graph** on a node deletes all its arrows and saved position (atomically) and sends it back to this panel; successors left without predecessors become ordinary standalone tasks. The panel is collapsible and counts its tasks; on screens under 768 px it becomes a **Loose (N) / Graph** tab switch.

## Task lifecycle

<p align="center">
  <img src="media/task-review.gif" alt="iworkflow task review: launch an agent, follow it live, review its diff and merge it" width="1000" />
  <br />
  <sub>One task end to end: launch, follow the agent live, review the diff, merge.</sub>
</p>

```text
starting → running ⇄ idle → finishing → awaiting_review → merged
                                              │               ↘ discarded
                                              ↓
              conflict · failed · interrupted ── Resume (gentle-shell --continue)
              rate_limited ── resumes by itself when the usage limit renews
```

| Situation | What the app does |
|---|---|
| Finishing a task | A dialog lists the processes that use the worktree (a terminal, a dev server, a child the agent left behind): their working directory, executable or open files are inside it. The task's own agent is not listed; it is stopped anyway. Checked processes are asked to exit (SIGTERM, then a kill after a few seconds; Windows ends them at once) before the commit, unchecked ones keep running, and *Cancel* changes nothing. On Windows only the executable and the working directory are detected, not open files. |
| Finish, discard or merge fails | The task goes back to the status it had: `interrupted` when the agent was already stopped (restartable and finishable), the previous status otherwise, with the error shown. A merge that already succeeded cannot be undone, so the task is recorded as `merged` even if the request was cancelled. |
| Conflict while integrating | `merge --abort`; the task moves to `conflict` and keeps its worktree. Resume the agent to resolve it. |
| Base branch with uncommitted changes | Rejects the merge without touching anything. |
| Base branch not checked out | Integrates in a temporary worktree. |
| Server restart | Active tasks move to `interrupted`; they can be resumed. |
| Provider usage limit reached | The task moves to `rate_limited` and is resumed automatically once the limit renews (it can also be resumed by hand). See [Usage limits](#usage-limits). |

## Usage limits

<p align="center">
  <img src="media/usage-limits.gif" alt="The usage bar showing the five-hour and weekly windows of Claude and Codex with warn and critical colors" width="1000" />
</p>

The app shows how much of your subscription limits you have consumed, so you know whether an agent is about to be throttled before launching more tasks.

- A **usage bar** shows, per provider, the rolling five-hour window and the weekly (seven-day) window with their consumed percentage and renewal time. The color changes to *warn* from 70 % and *critical* from 90 %.
- **Claude** is read from the OAuth credentials Claude Code stores on your machine and the Anthropic usage endpoint; **Codex** (ChatGPT) from the rate limits Codex writes into its session files, with no network. When a provider fails, the last good reading is shown marked as *stale*; when none exists it says it is unavailable.
- When an agent hits the limit the task becomes `rate_limited` and iworkflow resumes it by itself when the window renews.
- Reading Claude usage is optional and uses [`IWF_CLAUDE_CREDENTIALS`, `IWF_CLAUDE_USAGE_URL` and `IWF_CODEX_SESSIONS_DIR`](configuration.md#environment-variables).

## Task hooks

<p align="center">
  <img src="media/task-hooks.gif" alt="Creating a script hook, assigning it to a project event and seeing it run when a task starts" width="1000" />
</p>

The **Hooks** tab (⚓) holds a library of actions that run **before or after a task starts or finishes**. Create a hook once and assign it to the projects it applies to.

- **Kind:** a *script* (a program or a full command line, with optional arguments, environment variables and working directory) or an *agent* (a prompt run by an agent session).
- **Events and moments:** `task start` and `task finish`, each *before* (pre) or *after* (post). Every assignment is a project, an event and a moment, and the hooks of one of them run in the order you set by dragging.
- **On failure:** per assignment, *block* (abort the action), *warn* (report and continue) or *ignore*.
- **Templates:** arguments and agent prompts can use fields of the run such as `{{.Branch}}`, `{{.TaskTitle}}`, `{{.WorktreePath}}` or `{{.WorkspacePath}}`; an unknown field is an error, never an empty value.
- **Test and history:** *Test* runs a hook once in the project directory without recording anything; the history tab lists every run with its result. Each hook has a timeout so a stuck one cannot hold a task forever.
- The task detail shows the hooks that ran for that task.
- **Multi-project tasks:** the hook runs in the task's container folder (`IWF_WORKTREE_PATH` and `{{.WorktreePath}}` point to it), which is not a git repository itself; each project is a subfolder holding its own worktree. `{{.WorkspacePath}}` stays the primary project. To act on an extra project, set the hook's working directory to that subfolder (a relative path starts from the container).
