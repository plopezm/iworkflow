# How relay mode works

> 🇪🇸 [Versión en castellano](es/relay-how-it-works.md) · [← Relay mode](relay.md) · [← README](../README.md)

This page explains what happens, step by step, to a task that runs on a node. It follows one task from the moment you start it until its work is merged and its copies are cleaned up. For installing and configuring nodes, the security model and the limits, read [Relay mode](relay.md).

Two terms are used throughout:

- **Master**: the iworkflow that owns the task, the database and the interface.
- **Node**: an `irelay` process on another PC. It has no interface and runs only what the master asks.

## The whole life of a task

```mermaid
sequenceDiagram
    actor U as You
    participant M as Master (iworkflow)
    participant N as Node (irelay)
    participant A as Agent (claude)

    Note over U,N: 1. Start
    U->>M: Start the task (Run on: a node)
    M->>M: Checks that refuse before the claim
    M->>M: Claim the task, prepare the base
    M->>N: Upload the base as a git bundle
    N->>N: Verify the bundle, fetch into its cache
    M->>N: Create the task worktree
    Note over U,N: 2. Run
    M->>N: Open the terminal stream (claude, hook claude)
    N->>A: Start claude in a pseudo terminal
    A-->>N: Output and hook events
    N-->>M: Terminal frames and event stream
    M-->>U: The terminal, the tree, the diff
    Note over U,N: 3. Finish
    M->>N: Commit the pending work (WIP commit)
    M->>N: Fetch the task branch as a bundle
    M->>M: Store it under refs/relay/node/task
    Note over U,N: 4. Sync and cleanup
    M->>N: Remove the worktree, only if the branch and the worktree match
    N->>N: Remove the worktree and branch
    M->>M: Review and merge from its copy, then release the ref
```

## 1. The pieces and who owns what

| Piece | Master | Node |
|---|---|---|
| Tasks, status, prompts and settings | Yes, in its database | No |
| Interface | Yes | No, it is headless |
| Repositories and credentials | Yes: the real repositories, origin and every git or agent credential | Cache repositories only, under `relay-cache/` in an allowed root. They have no remote |
| Task worktrees | Knows their paths | Creates and removes them, inside its allowed roots |
| Agent | Names the program and its flags | Runs `claude` from its own `PATH`, with its own login |
| Certificate | In the `relay/` folder of its data folder | In its `--data-dir` (`~/.irelay` by default) |

The node has no task state of its own. Everything in its cache and its worktrees comes from the master's transfers, so it can be rebuilt from them. Its only other files are its certificate and the hook settings and event files of its agents.

## 2. Trust between the two

1. Each side has its own certificate. The master dials the node over HTTP/2 with **mutual TLS**.
2. **Fingerprints are pinned both ways.** The node accepts only the master whose fingerprint it was started with (`--master-fingerprint`). The master accepts only the node whose fingerprint you pinned when you added it. Neither side checks anything else about the other.
3. **Handshake.** The master sends `GET /relay/v1/hello` with the header `Relay-Protocol-Version: 3`. If the versions match, the node answers with its name and fingerprint. If they do not, it answers HTTP 426 and names both versions. Every later route checks the same header.
4. **Allowed roots.** The node resolves each path it receives to its real location and works only inside its roots. A path that leaves them, or a symbolic link that does, is refused with `outside_roots` (HTTP 403).

*Who acts:* the person who runs the node sets its roots and the master fingerprint once. You pin the node's fingerprint in the master when you add it.

## 3. Choosing the node, and the refusals before the claim

1. In the task form, under **Advanced options**, **Run on** lists **This PC** and each enabled node. You can change it only while the task is in backlog.
2. When you start the task, the master runs these checks **before it claims the task**, in this order. The first one that fails stops the start:
   - The node must be enabled and known to the master.
   - The agent must be in **Terminal** mode. Chat (stream-json) is refused.
   - The task must have no attached images.
   - The task must not be multi-project.
   - The task must have no related projects.
   - The agent must be Claude Code, pi or gentle-shell. Cursor and agy are refused on a node.
3. Every refusal leaves the task in **backlog**, with a message in your language (English, Spanish, Chinese, German or French). Nothing is created on the node, and nothing is sent to it.

*Who acts:* you, in the form; the master runs the checks. Nothing is sent to the node for a refusal.

## 4. Start: the code travels to the node

1. **The master claims the task** (backlog → starting). The claim applies only if the task still has the node it was loaded with.
2. **The master prepares the base branch**:
   - For a base such as `origin/main`, the master first refreshes that branch from origin. If the refresh fails (the remote does not answer, times out or refuses access), the start stops. A stale copy is never sent in its place.
   - For a local base, the master uses its local commit, unpushed commits included.
   - It packs only the **committed** history of the base into a git bundle. Uncommitted changes never travel. Each start sends the whole history of the base.
3. **The master uploads the bundle** to the node with `POST /relay/v1/git/bundle`, on the same HTTP/2 connection the other channels use.
4. **The node verifies and stores it.** It runs `git bundle verify`, fetches the bundle into a cache repository under `relay-cache/` in one of its roots, and refuses any path outside its roots.
5. **The node creates the task worktree** on the task branch. It also records the base commit the worktree was created from, so a later diff does not need the master.
6. **If anything fails**, the master reverts the claim and the task returns to **backlog** with the error shown. Worktrees this start already created are removed with their branch.

*Who acts:* the master prepares and sends; the node verifies, stores and creates. Nothing is sent to origin from the node, and no git credential leaves the master.

## 5. The agent runs on the node

1. **The master opens the terminal stream** with `POST /relay/v1/terminal`. The first frame is a JSON request with the folder (the task worktree, relative to the node root, with forward slashes), the program name (`claude`, `pi` or `gentle-shell`), its flags, the hook name (`claude` for Claude Code, `pi` for pi and gentle-shell), and the terminal size.
2. **The node checks the program.** It looks up the program on its own `PATH`, or at its `--agent-bin` path. If it is missing, the node refuses with `program_not_found` (HTTP 422) and names the program to install or configure on that node.
3. **The node writes the hook settings for this launch.** The file is named for this launch only, and sits under `relay-cache/agent-hooks/`, in a folder for the worktree. It registers Claude Code's hooks (`UserPromptSubmit`, `Stop`, `Notification`, `PostToolUse` and `PermissionDenied`). Each hook runs the node's own `irelay` binary, which writes the events to `relay-cache/agent-events/`. The settings are passed to `claude` with `--settings`.
4. **The program starts in a pseudo terminal** (ConPTY on Windows).
5. **Frames flow both ways.** Each frame is one kind byte, a 4-byte length and the payload. The master sends input and resize frames, and the node sends output back. A frame's payload may not exceed 64 KiB. A resize must be between 1 and 1000 rows and columns. The last frame is the exit frame, with the program's exit code (`-1` when it was killed).
6. **When the launch ends**, it removes its own settings file.

For `pi` and `gentle-shell` the node does not use settings. It writes the pi extension it embeds, in a file of its own for the launch, and loads it with `-e`. It sets `IWF_SIDE_CHANNEL` (the events file of the task) and `GENTLE_SHELL_INTERACTIVE_HOST=1` in the environment of the program. The extension writes the same lines as on this PC, and the launch removes its file when it ends.

The terminal you see is this session. The agent runs with the node's own environment. The master sends no secret, and each agent login is configured by hand on the node.

*Who acts:* you use the terminal; the master relays; the node runs the program.

## 6. What you see while it runs

- **File tree, file viewer, git changes and content search** are read through the node: the tree (`worktree/tree`), a text file (`worktree/read`), the committed version of a file (`worktree/base`), the git status (`worktree/changes`), the file list (`worktree/files`), the content search (`worktree/search`) and images (`worktree/image`).
- **The live diff** is computed on the node, against the base commit recorded when the worktree was created (`worktree/diff`).
- **A new session is not offered for a node task.** A terminal task has none, here or on a node: the button is hidden, and a request for one is refused before the node is asked.
- **Writes are refused.** Saving, staging, unstaging, discarding and committing a file on a remote task return a message that says only the agent on the node changes its files. The message is translated.
- **Hook and notification events** flow from the node to the master on the event stream (`POST /relay/v1/events`). The node sends one frame per event, with a sequence number, the kind, the task and the payload. A quiet stream receives a heartbeat every 15 seconds. The master treats 45 seconds of silence as a dead node and reconnects, with a backoff that starts at 1 second, doubles, and stops at 1 minute. The backoff restarts after a stream delivers an event or stays open for at least 30 seconds.

*Who acts:* you read; the master asks the node; the node answers from the worktree.

## 7. Finish: the work comes back

1. **The task finishes.** The master asks the node to commit the pending work with `worktree/commit`. The node runs `git add -A` and makes one **WIP commit**: tracked files, and untracked files that git does not ignore. If nothing is pending, no commit is made.
2. **The master fetches the branch.** `branch/bundle` returns a bundle of the task branch, and the head it holds in the `X-Relay-Branch-Head` header. The master keeps the branch under **`refs/relay/<node>/<task>`** in its own repository.
3. **The master asks the node to remove the worktree**, but only after it holds that copy. It sends the head it confirmed to `worktree/remove`. The node removes the worktree and the branch only if:
   - the branch, when it still exists, points at the confirmed commit (otherwise: `head_moved`, HTTP 409), and
   - the worktree is clean (otherwise: `worktree_dirty`, HTTP 409).
   A refusal keeps the worktree. The master retries, and the next sync commits the pending changes again before it fetches, so a dirty worktree clears once the work is committed.
4. **When the branch is gone**, the node removes the worktree with `git worktree remove --force`. That deletes the **ignored files** in the worktree too. This is the accepted behavior: the node keeps no copy of ignored files.

*Who acts:* the master decides and confirms; the node commits and removes.

## 8. Offline node

1. If the node is unreachable when the task finishes, the task shows the **Pending sync** badge. The pending state is stored in the master's database, so it survives a restart of the master.
2. The master retries the sync **every 30 seconds**.
3. **One sync at a time per task.** Sync, resume, new session and related-project restart share a per-task turn, so two of them never change the worktree at once.
4. **Before it removes anything**, the master re-reads the task. A task that was resumed in the meantime is never removed.
5. **Stale copies are released.** When a task resumes, its worktree is live again, so the master releases the copy of its last result.

*Who acts:* nobody needs to act; bring the node back online and the next retry completes the sync.

## 9. Review and merge on the master

1. **Diff, pin range and merge run on the master** from the copy under `refs/relay/<node>/<task>`. The node is not needed.
2. **Before the copy exists**, these actions fail closed with a "not synced yet" message, translated like the other refusals.
3. **After a merge or a discard**, the master releases the copy. If the release fails, the sweep that runs every 30 seconds deletes it later.
4. **Discarding a task that never synced** removes its worktree on the node, best effort. If the node is offline, the master logs the worktree that stayed behind, and it has to be removed by hand on the node.

*Who acts:* you review and merge on the master.

## 10. What is cleaned up, and where

| Where | What | When |
|---|---|---|
| Node | The task worktree and its branch | After the master confirms its copy, or on discard of a task that never synced (best effort) |
| Node | The hook settings of a launch | When the launch ends. Settings left by a node that stopped during a launch are swept after 24 hours, at most once an hour |
| Node | Agent event files | Pruned when they have not changed for 7 days |
| Master | `refs/relay/<node>/<task>` | After a merge or a discard. Also when the task resumes. A failed release is retried by the sweep |

## 11. When something fails

| Failure | What happens | What you do |
|---|---|---|
| The node is disabled, removed or unknown when you start | The start is refused before the claim. The task stays in backlog, and nothing is created on the node | Enable the node, or choose **This PC** |
| A refusal of the start (chat, images, multi-project, related projects, another agent) | The task stays in backlog, and nothing is created on the node | Change the setting the message names, or run the task on this PC |
| The base cannot be refreshed from origin | The start stops, the task returns to backlog, and nothing is sent | Check the remote and retry |
| The base branch is missing on origin | The start stops, the task returns to backlog | Use an existing base |
| The node does not answer during the upload or the worktree creation | The start stops, the task returns to backlog | Bring the node back and start again |
| The node has no `claude` on its `PATH` | The launch fails, and the task ends **failed**. The worktree stays on the node | Install `claude` on the node, configure its login, then resume the task |
| The node is down while the task runs | Terminal and live reads fail until the node answers again. Hook events resume when the event stream reconnects | Wait, or bring the node back |
| The node is offline when the task finishes | **Pending sync**. The master retries every 30 seconds | Nothing. Bring the node back |
| The node's worktree has uncommitted changes at removal | The worktree is kept (`worktree_dirty`) and the sync retries | Nothing. The next sync commits the pending changes |
| The branch on the node moved after the master confirmed it | The worktree is kept (`head_moved`) | Check the branch on the node; the next sync repeats the confirmation |
| You try to review or merge before the sync | Refused with a "not synced yet" message | Wait for the sync, or bring the node back |
| You discard a task that never synced and the node is offline | The master cannot remove the node worktree and logs it | Remove that worktree by hand on the node |
| A saved file, stage, unstage, discard or commit on a remote task | Refused with the read-only message | Let the agent on the node make the change, or run the task on this PC |
| Master and node run different protocol versions | Refused at the handshake (HTTP 426), and the message names both versions | Rebuild the older side from the same source |
| The node presents another certificate than the pinned one | The node shows **Untrusted certificate** and is not used | Check the fingerprint, or copy the new one from the node |

## Wire routes

Every route below is served by the node. Every route except the handshake is a `POST`. The handshake is a `GET`. Each route checks the protocol version header, and each one works only inside the node's roots.

| Route | Used for |
|---|---|
| `GET /relay/v1/hello` | Handshake: the node's name and fingerprint, or HTTP 426 on a version mismatch |
| `POST /relay/v1/git/bundle` | Upload of a base bundle |
| `POST /relay/v1/git/worktree/create` | Create the task worktree and its branch |
| `POST /relay/v1/git/worktree/exists` | Check that a worktree exists |
| `POST /relay/v1/git/worktree/remove` | Remove a worktree and its branch, only after the confirmed head matches and the worktree is clean |
| `POST /relay/v1/git/worktree/commit` | Make the WIP commit of the pending work |
| `POST /relay/v1/git/branch/bundle` | Bundle of the task branch, with its head in `X-Relay-Branch-Head` |
| `POST /relay/v1/git/worktree/diff` | Live or committed diff of the worktree |
| `POST /relay/v1/git/worktree/tree` | List one folder of the worktree |
| `POST /relay/v1/git/worktree/read` | Read one UTF-8 text file |
| `POST /relay/v1/git/worktree/base` | Committed version of one file |
| `POST /relay/v1/git/worktree/changes` | Git status of the worktree |
| `POST /relay/v1/git/worktree/files` | Files the worktree does not ignore |
| `POST /relay/v1/git/worktree/search` | Content search in the worktree |
| `POST /relay/v1/git/worktree/image` | Read or check one image of the worktree |
| `POST /relay/v1/terminal` | The terminal stream of the agent |
| `POST /relay/v1/events` | The event stream of hooks and notifications |

For setup, the security model and the limits, read [Relay mode](relay.md).
