# iworkflow Architecture

> 🇪🇸 Versión en castellano: [ARCHITECTURE.es.md](ARCHITECTURE.es.md)

A map of the iworkflow code: where things live, how they are wired and how to add to them. Product behaviour is in [README.md](README.md) and the pages under [docs/](docs/getting-started.md) (workspace and lifecycle, integrations, configuration, production, desktop, mobile); coding and process rules are in [AGENTS.md](AGENTS.md). File paths are relative to the repository root and diagrams use [Mermaid](https://mermaid.js.org/).

## Contents

1. [Overview](#1-overview)
2. [Repository layout](#2-repository-layout)
3. [Architecture rules](#3-architecture-rules)
4. [Startup and composition root](#4-startup-and-composition-root)
5. [Anatomy of a module: `tasks`](#5-anatomy-of-a-module-tasks)
6. [Agent runtimes](#6-agent-runtimes)
7. [Persistence](#7-persistence)
8. [Frontend](#8-frontend)
9. [Other modules and `internal/core`](#9-other-modules-and-internalcore)
10. [Relay mode (master and nodes)](#10-relay-mode-master-and-nodes)
11. [Configuration and data folder](#11-configuration-and-data-folder)
12. [Testing](#12-testing)
13. [Commands and adding a feature](#13-commands-and-adding-a-feature)

---

## 1. Overview

iworkflow is a self-hosted web app that launches AI coding agents in parallel. Each task runs an agent in its own **git worktree**; the user reviews the diff and merges or discards it.

- **Backend:** Go, `net/http` + `chi`. Two server binaries (`cmd/iworkflow` for the desktop app, `cmd/iworkflow-server` headless) that share their start-up in `internal/serverboot`, plus the relay node binary (`cmd/irelay`) for relay mode, and no CGO except the optional speech recognizer (`sherpa` build tag).
- **UI:** server-side rendering with `templ`, interactivity with `htmx`, Tailwind CSS. Own JavaScript only where htmx does not reach (terminal, editor, diffs, dock), always under `web/static/`.
- **Data:** SQLite (`modernc.org/sqlite`, pure Go) through `sqlc`-generated queries; `goose`-style SQL migrations embedded in the binary.
- **Real time:** SSE for task events and refreshes, WebSocket for terminals.
- **Desktop:** `electron/` wraps the same server in a window; it is a shell, not a second implementation.
- **Relay:** a task can run on another PC through an `irelay` node. The master keeps the database, the UI and every git credential (section 10).

## 2. Repository layout

```text
cmd/iworkflow/          desktop server binary: main (stamps the version)
cmd/iworkflow-server/   headless server binary: main (same start-up, never opens a browser)
internal/serverboot/    the shared start-up: flags, HTTPS listener (secure.go), log setup, data folder move (movehome.go), agent hook (side_channel.go)
cmd/irelay/             relay node: flags, startup block, the side-channel hook command (section 10)
internal/
  app/                  composition of all modules, router, shell, cross-module bridges
  core/                 transversal code; never imports internal/modules; relayproto/ is the master-node wire protocol
  irelay/               the relay node (section 10): HTTP handlers, roots, pty, agent events and hooks
  modules/<feature>/    one vertical slice per feature (section 3)
docs/                   user documentation (docs/*.md, docs/es/*.md), the GIFs (docs/media/) and the screenshots (docs/screenshots/)
web/                    tailwind.css and static assets (web/static/: compiled CSS, JS)
electron/               desktop shell (translucent window decisions in src/window-style.js) and Windows/macOS/Linux installers
tests/modules/<f>/      integration tests per module (temporary SQLite)
end2end/                Playwright suites; end2end/go/run_go.sh runs them against the Go server
scripts/                packaging helpers (stage_server.sh, copy_sherpa_libs.sh) and the documentation GIF recorder (see docs/media/README.md)
```

The migrations live in `internal/core/db/migrations/` (embedded in the binary).

## 3. Architecture rules

Hexagonal architecture with vertical slicing. Every feature is a package under `internal/modules/<feature>/`:

```text
domain/        models/ errors/ ports/{inbound,outbound}   pure Go
application/   one file per use case (Execute(ctx, input))
infrastructure/
  adapters/inbound/    HTTP handlers + dto/
  adapters/outbound/   persistence/ (sqlc), api/, storage/, git/, runtime/, ...
  di/<feature>_module.go   builds adapters and use cases, exposes Routes(r chi.Router)
presentation/  state/ pages/ components/   .templ views
```

Dependency direction (enforced with `depguard` in `.golangci.yml`):

| Layer | May import |
|---|---|
| `domain` | `domain` and I/O-free stdlib only |
| `application` | `domain` |
| `infrastructure` | `domain`, `application` |
| `presentation` | reaches `application` only through handlers and DTOs |
| `internal/core` | never `internal/modules` |

Outbound ports (interfaces) live in `domain/ports/outbound/` and are implemented in `infrastructure`; inbound ports exist only when a use case needs an explicit contract. Modules never import each other: what one needs from another is exposed through a domain port and mapped in `internal/app` (see `internal/app/bridges.go`). Relay mode is the largest case of this: the node ports of `tasks`, `terminal` and `project_tree` are bridged in `internal/app` (section 10). All I/O methods take `context.Context` first, and time and ids are injected.

## 4. Startup and composition root

```mermaid
flowchart LR
  main["internal/serverboot (both main packages)"] --> env[".env + log setup"]
  env --> cfg["config.FromEnv"]
  cfg --> db["db.Open + db.Migrate"]
  db --> prefs["load preferences"]
  prefs --> app["app.New: build modules"]
  app --> http["HTTPS listener (self-signed or IWF_TLS_CERT/KEY)"]
```

1. `main` loads the `.env` of the working folder, opens the log (`$IWF_HOME/logs/iworkflow.log`, rotated by size) and parses the flags (`internal/core/launch`).
2. `serve` reads the configuration (`internal/core/config`), opens SQLite and applies the embedded migrations.
3. The saved preferences (network access, port, token) decide the bind address, unless `--addr` / `IWORKFLOW_ADDR` pins it (`internal/core/listen`).
4. `app.New` (`internal/app/app.go`) builds one `Module` per feature through its `di.NewModule(deps)` and collects their `Routes`. It also owns the cross-module bridges, the shell page and background loops (task graph, resume, prune).
5. The HTTPS listener (`internal/core/tlsx`) serves the app on the listen port; only `IWF_TLS=off` (tests and CI) serves plain HTTP instead. Shutdown waits for every goroutine; a restart request from the UI exits with code 75 when `IWF_SUPERVISED` is set (`internal/core/restart`).

There is no global state and no DI framework: dependencies travel through constructors, and the `*sql.DB` never reaches a handler.

## 5. Anatomy of a module: `tasks`

`tasks` is the largest module and shows the whole pattern (`internal/modules/tasks/`).

- **Domain** (`domain/models`): `Task` and its value objects (`TaskStatus`, priority, resource limits, agent options, attachments, task graph, usage limit). Status values: `backlog`, `starting`, `running`, `idle`, `finishing`, `awaiting_review`, `merged`, `discarded`, `conflict`, `failed`, `interrupted`, `rate_limited`.
- **Ports** (`domain/ports/outbound`): `TaskRepository`, `TaskGraphRepository`, `AgentRuntime`, `Worktree`, `AgentCatalog`, attachments, events, related projects, and the node ports of relay mode (section 10).
- **Use cases** (`application`): one file each, e.g. `create_task`, `finish_task`, `discard_task`, `add_task_dependency`, `get_task_graph`, `prune_merged_tasks`.
- **Inbound** (`infrastructure/adapters/inbound`): handlers per resource (board, detail, diff, form, composer, files, graph, subagents), `sse.go` for the live stream and `dto/`.
- **Outbound** (`infrastructure/adapters/outbound`): `persistence` (sqlc), `git` (worktrees and merge), `runtime/{pi,claude,cursor,agy}`, `events`, `files`, `storage`, `probe`, and `host` (the worktree router and the relay hosts, section 10).
- **Background** (`infrastructure/background`): loops that start tasks whose predecessors are merged, resume interrupted tasks and tasks stopped by a usage limit (`rate_limited`, resumed when the window renews), and prune merged ones. `internal/app/tasks_loops.go` owns their goroutines.
- **Lifecycle hooks** (`application/lifecycle_hooks.go`): before and after a task starts or finishes, the lifecycle asks a `task_hooks` port for the hooks to run; the bridge lives in `internal/app` (section 9).
- **Presentation** (`presentation/{state,pages,components}`): templ pages for create, detail, diff and edit.

Starting a task, end to end:

```mermaid
sequenceDiagram
  participant B as Browser (htmx)
  participant H as Handler
  participant U as Use case
  participant G as Git worktree
  participant R as Agent runtime
  B->>H: POST start
  H->>U: Execute(ctx, input)
  U->>G: create worktree on a new branch
  U->>R: Start(task, spec)
  R-->>U: events (text, tools, dialogs)
  U-->>B: SSE "changed" / "activity"
```

When the agent finishes, the task moves to `awaiting_review`; merging integrates with `--no-ff` (on a conflict it aborts and sets `conflict`), discarding removes the worktree.

### Side questions (btw)

A btw question forks the task's session and never touches the main conversation: the fork uses `--fork-session` and `--no-session-persistence`, and it is not in the process registry, so the main agent is never signalled.

| Piece | Where | Role |
|---|---|---|
| `BtwRuntime` port | `domain/ports/outbound` | `Ask(ctx, taskID, cwd, question, sink)` streams `BtwDelta` events and ends with exactly one terminal event: `BtwDone` (with tokens) or `BtwFailed` |
| Claude fork | `runtime/claude/btw_runtime.go`, `btw_stream.go` | `claude -p --continue --fork-session --no-session-persistence --tools "Read,Grep,Glob" --strict-mcp-config --output-format stream-json`, run in the worktree with the question after `--`. Its process group is killed when the context ends |
| Pi fork | `runtime/pi/pi_btw_runtime.go`, `pi_btw_args.go`, `pi_btw_stream.go` | `pi -ne -ns [-e <provider extension>] --fork <session file> --session-dir <temp> --tools read,grep,find,ls --mode json -p`, one process per question, the question on stdin, run in the worktree. The temporary session folder is removed afterwards and the process group is killed when the context ends. One instance serves `pi` and another `gentle-shell`, with their own binary |
| Codex fork | `runtime/codex/btw_runtime.go`, `btw_protocol.go`, `btw_process_unix.go` | `codex app-server --disable=<features>`, one process per question: `initialize`, then `thread/fork` of the chat thread (`ephemeral`, `sandbox: read-only`, `approvalPolicy: untrusted`, `excludeTurns`), then `turn/start` with the question on the fork. Approvals are declined and unknown requests refused. The process group is killed when the answer ends or the context is cancelled. A thread codex no longer has is `ErrBtwSessionGone`, so the caller forgets the session |
| Router | `runtime/agent_runtime_router.go` | Dispatches by runtime, as `AgentRuntime` does: `WithBtw` registers one `BtwRuntime` per runtime id, and `Start` records the btw adapter of the runtime the task runs in chat. A terminal task, or a runtime without one, makes `Ask` return `ErrBtwUnsupported`; `AgentRuntime` is not widened |
| `application.Btw` | `application/btw.go` | In-memory manager: one thread per task, one streaming turn at a time, `Snapshot` returns copies. Each fork runs in a goroutine it owns; `Discard` cancels it and waits; `forget` does the same and then deletes the stored questions (on `OnSessionDropped`: discard, reset to backlog, new session); `Close` runs on shutdown (`CloseBtw`, before `StopAgents`). A follow-up carries the last 6 answered turns, answers cut at 2000 runes |
| Handlers | `inbound/btw_handlers.go` | `POST /tasks/{id}/btw` (field `message`) asks and answers the thread; `GET` answers the thread, or the empty placeholder; `DELETE` discards it. Refusals are 400 (bad question), 404 (no task), 409 (no capability, task not runnable, busy) or 500 (unexpected, logged, generic text) |
| Capability | `models.AgentCapabilities.Btw` | The claude, pi, gentle-shell and codex chat adapters set it. Without it the composer offers no btw mode (`CanBtw`). The composer has no btw button: Alt+B and a leading `/btw ` enter the mode |
| Store | `persistence/task_btw_question_repository.go`, migration `20261222100000_create_task_btw_questions.sql` | Table `task_btw_questions`: one row per question, written when it is asked (streaming) and ended once with its answer or failure. Rows cascade with their task, and a discard, a reset to backlog or a new session deletes them (`DeleteByTask`, through `forget`). At start-up the rows a restart left streaming are failed (`ReconcileInterrupted`) |
| List and answers | `inbound/btw_questions_handlers.go`, `presentation/components/btw_questions.templ` | Dock tabs `/tasks/{id}/questions` (one card per question) and `/tasks/{id}/questions/{qid}` (the answer). The ask box posts to `POST /tasks/{id}/questions-ask`; the btw entry of the actions is `GET /tasks/{id}/btw-entry`. A question accepted by any ask answers `HX-Trigger: btw-questions-changed`, which the list and the entry refresh on |

The thread is drawn by `BtwSlot`, a sibling of the transcript container and not a child of it: the transcript morph-refreshes on every activity and would remove it. While a turn streams, the thread polls `GET` every 600 ms (`hx-sync="this:replace"`, `hx-swap="morph:outerHTML"`). `web/static/js/btw.js` keeps the disclosure state and the text selection through each morph and handles keys, copy and the move of an answer; questions, answers and discards are always server requests. The detail page restores the thread from `Snapshot` on reload.

The list and its answers are read from the store, not from the thread: `Btw.Questions` lists them newest first and `Btw.Question` reads one (a question of another task is not found). The answer tab reads the live text of its turn while the thread holds it, because the store keeps the answer only when it ends. The list and the entry refresh on the task stream and on `btw-questions-changed`; they poll every 600 ms only while an answer streams.

## 6. Agent runtimes

Every runtime implements the `AgentRuntime` port and declares its capabilities honestly (dialogs, resume, model selection, thinking levels, steer, follow-up, subagents, btw side questions). `runtime/agent_runtime_router.go` picks the adapter by runtime id; `runtime/agent_process.go` holds what child-process agents share (login shell with `exec`, clean environment, resource limits, supervised stop).

| Runtime | Binary | Protocol | Notes |
|---|---|---|---|
| `gentle-shell`, `pi` | `IWF_GENTLE_SHELL_BIN`, `IWF_PI_BIN` | JSONL RPC (`runtime/pi`) | Full capabilities, including steer, follow-up, subagent activity (`gentle-agents` widget) and btw side questions (section 5). |
| `claude` | `IWF_CLAUDE_BIN` | `claude -p` stream-json over stdio (`runtime/claude`) | Permission prompts become dialogs; launched with `acceptEdits`; reads the worktree's `AGENTS.md`. Models are static aliases. Btw side questions fork its session (section 5). |
| `cursor` | `IWF_CURSOR_BIN` | ACP, JSON-RPC 2.0 (`runtime/cursor`) | The session id of each task is stored in `$IWF_HOME/cursor-sessions/<task>` to resume with `session/load`; the model list comes from the agent. |
| `agy` | `IWF_AGY_BIN` | ACP, JSON-RPC 2.0 (`runtime/agy`) | The session id of each task is stored in `$IWF_HOME/agy-sessions/<task>` to resume with `session/load`; the model list comes from the agent over ACP. Supports thinking levels. |

Each codec translates between the runtime's wire format and the domain `AgentCommand` / `AgentEvent` types, so the use cases and the UI do not know the protocol.

**Adding an agent:** implement `AgentRuntime` in `runtime/<agent>/`, register it in the router with its runtime id, add the variant to `AgentRuntime` in `agent_settings` (and its binary or model catalog), and test it with a fake process (`tests/fixtures/`) plus protocol-mapping tests. Domain, use cases and UI do not change.

## 7. Persistence

- SQLite file `$IWF_HOME/workspaces.db`, opened by `internal/core/db` in WAL mode with a busy timeout. Migrations are SQL files in `internal/core/db/migrations/`, embedded and applied at startup (`-- +goose Up` / `Down`); `goose redo` must work for every new one.
- Each module owns its schema access: queries live in `persistence/queries/*.sql`, `persistence/sqlc.yaml` configures `sqlc`, and the generated code goes to `persistence/gen/`. Repositories map rows to domain models; generated types never leave the package. No SQL is built by string concatenation.
- Files that do not belong in the database live in the data folder: task worktrees, attachments, the `AGENTS.md` library, Cursor session ids and the speech model.
- Relay mode adds the `relay_nodes` table and the `node_id` and `result_pending_since` columns of `tasks` (section 10).

## 8. Frontend

- The **server is the source of truth**. A handler returns a templ fragment when `HX-Request` is present and the full page otherwise; screen state is a view-model built by the handler (`presentation/state`).
- Pages open as tabs of the **dock** (`internal/core/dock`): a tree of split groups, each with tabs; `internal/core/urlpath` encodes file paths in tab URLs.
- Live updates use one SSE stream per page (`/api/tasks/events`) and `internal/core/refresh` / `internal/core/notify` to announce changed data across modules. Terminals use a WebSocket (`terminal/.../terminal_ws.go`) that accepts only same-origin requests.
- Browser-side JavaScript lives in `web/static/js/` with plain-Node unit tests; CSS is built from `web/tailwind.css` into `web/static/app.css`.
- **Appearance** is server state: `preferences` stores it, `internal/core/web` installs an `AppearanceSource` that runs once per request, and the shell renders it as `data-theme`, `data-palette`, `data-glow` and CSS variables (`--glass-bg`, blur, window tint) on `<html>`, so the first paint already has the right look. The cards (`internal/core/components/appearance_card.*`, `palette_picker.templ`, `theme_toggle.templ`) are driven by `web/static/js/appearance.js`, which saves through the preferences endpoints and keeps the previous look when saving fails. The slider ranges and defaults come from the domain, never from the client.
- Text is localized through `internal/core/i18n` (per-request locale, messages per module).

## 9. Other modules and `internal/core`

| Module | Purpose |
|---|---|
| `workspaces` | Register, edit and delete workspaces; directory browser. |
| `tasks` | Task lifecycle, board, graph, diff, events (section 5). |
| `terminal` | PTY terminals (`creack/pty`) streamed over WebSocket. A task that runs on an irelay node opens its terminal through the node (section 10). |
| `agent_settings` | Per-workspace runtime, model, thinking and limits. |
| `agents_files` | `AGENTS.md` library and installation into a workspace. |
| `project_tree` | File tree, editor, git status/stage/commit of a project. The tree and files of a task on a node are read through the node (section 10). |
| `code_hosting` | GitLab and GitHub merge/pull requests and CI status. |
| `jira` | Jira Server / Data Center import, lanes, conversion to tasks. |
| `preferences` | Language, network access, port, access token, restart request, and the **appearance** (color scheme, palette, panel/blur/window transparency, chat bubbles, glow), stored in SQLite and served by `appearance_handlers.go`. |
| `open_with` | External launchers and executable picker. |
| `transcription` | Voice dictation with sherpa-onnx (Qwen3-ASR). |
| `task_hooks` | Library of hooks (script or agent) assigned per project to `task_start` / `task_finish`, pre or post, with a failure policy (`block`, `warn`, `ignore`), a test run and a run history. Agent hooks run as an ephemeral agent session (no task row, no graph node) through the bridges in `internal/app/task_hooks_*_bridge.go`, which connect it to the tasks module without importing it. |
| `usage_limits` | Usage bar: five-hour and weekly windows of the Claude subscription (OAuth credentials + usage endpoint) and of Codex (newest session rollout file, no network). A cache serves the last good reading as stale when a provider fails. |
| `engram` | Read-only client of the local Engram HTTP API (`IWF_ENGRAM_URL`): memory counts per workspace and recent memories per task. Off when the variable is unset. |
| `workspace_groups` | Named groups of workspaces: create, rename, delete and arrange them; the workspace list shows each under the heading of its group. |
| `workspace_branches` | Lists and manages the branches of a workspace repository (local and remote, without blocking on a fetch) for the base-branch select and the branch manager. |
| `memories` | Read-only browser of the memories of a workspace (list and detail, content rendered as Markdown) over a `MemoryProvider` port that the Engram client satisfies through `internal/app`. |
| `logs` | Card that polls the tail of the application log (`get_logs`, `/logs/card`). |
| `data_home` | Settings card that requests moving the data folder; the move itself runs at startup (see below). |
| `relay_nodes` | Registry of the irelay nodes (address, pinned fingerprint, enabled), their health probe, and the master fingerprint shown in the settings card (section 10). |

| `internal/core` package | Purpose |
|---|---|
| `config`, `env` | Process configuration (`.env`, `IWF_*`) and child-process environment. |
| `db`, `logfile`, `logx` | SQLite and migrations; size-rotated log; `slog` helpers. |
| `web`, `components`, `site`, `browser` | `Module` contract, middlewares, shared templ components, static assets, browser contract. |
| `listen`, `tlsx`, `launch`, `restart` | Bind address, TLS, flags and opening the browser, supervised restart. |
| `gitx`, `process`, `linediff` | git CLI runner, process-tree kill, per-line change marks. |
| `relayproto` | Master-node wire protocol: handshake and `ProtocolVersion`, mutual-TLS fingerprint pinning, stream framing, DTOs and route constants (section 10). |
| `datahome`, `sidechannel` | Data-folder pointer and move engine (section 11); translation of an agent's hooks into neutral lifecycle events for Terminal mode (`claude_hook.go`), shared by the hidden hook command and the terminal runtime. |
| `dock`, `i18n`, `markdown`, `urlpath`, `refresh`, `notify` | Workspace shell, locales, safe Markdown, URL paths, change notices. |

## 10. Relay mode (master and nodes)

Relay mode runs a task on another PC. The **master** is an ordinary iworkflow: it owns the database, the UI, the repositories and every git credential. A **node** is `irelay` (`cmd/irelay`), a binary with no interface that does what the master asks, and only inside the folders its operator allowed. What the user sees, how to set it up and the limits are in [docs/relay.md](docs/relay.md); the step-by-step walk-through is in [docs/relay-how-it-works.md](docs/relay-how-it-works.md).

### Components and channel

```mermaid
flowchart LR
  subgraph master["Master: cmd/iworkflow"]
    ui["UI and use cases<br/>tasks, terminal, project_tree, relay_nodes"]
    router["host.WorktreeRouter"]
    relay["host.RelayRemote"]
    local["local git adapter"]
    db[("SQLite<br/>relay_nodes, tasks")]
    repos["master repositories<br/>refs/relay/NODE/TASK"]
    ui --> router
    ui --> db
    router -->|"no node in the context"| local --> repos
    router -->|"node in the context"| relay
  end
  subgraph node["Node: cmd/irelay"]
    handlers["internal/irelay handlers<br/>git, live, tree, read, terminal, events"]
    roots["Roots: allowed folders"]
    pty["pty sessions"]
    cache["relay-cache/ inside a root<br/>cache repos, agent-hooks, agent-events"]
    handlers --> roots
    handlers --> pty
    handlers --> cache
  end
  relay ==>|"HTTP/2 over mutual TLS, /relay/v1/..."| handlers
```

The master dials the node over HTTP/2 on mutual TLS. Every operation is a request under `/relay/v1/` (`relayproto.BasePath`), and both sides pin the other's certificate by fingerprint (see [Security boundaries](#security-boundaries)).

### Responsibilities

| Concern | Master (`cmd/iworkflow`) | Node (`cmd/irelay`) |
|---|---|---|
| Tasks, board, graph, status, database | Owns all of it (`tasks`, `relay_nodes`) | Nothing. It has no database |
| Node registry (address, pinned fingerprint, enabled) | `relay_nodes` table, health probe, settings card | Nothing |
| Repositories, base branches, `origin` and its credentials | Owns them; fetches `origin` when the base is `origin/X` | Nothing. It never talks to `origin` and never receives a credential |
| Code of a task | Packs the base into a `git bundle` and sends it | Verifies the bundle into a cache repository and creates the worktree from it |
| Task worktree and branch | Chooses the branch and keeps a copy of the result | Holds the worktree inside an allowed root until the master confirms its copy |
| Agent, TUI mode | Chooses the program, its flags and the hook name | Runs the program in a node terminal with its own environment and logins; writes the hook settings |
| Live diff, file tree and file reads of a running task | Calls the node through `RelayRemote` | Computes them on the worktree |
| Diff, merge and discard after the result is synced | Computes them on the copy under `refs/relay/<node>/<task>` | Nothing |
| Agent events and hooks | Follows the node's event stream and hands each event to the task sink | Publishes the lines it reads from `relay-cache/agent-events/` |

Agent logins (Claude, Codex and the rest) are configured by hand on each node. The master never distributes secrets.

### Module boundaries and the composition root

Each module declares the node ports it needs; no module imports `relay_nodes` or `internal/irelay`. `internal/app` binds the ports to their implementations:

| Module | Port (file under `domain/ports/outbound/`) | Implemented by | Bound in |
|---|---|---|---|
| `tasks` | `NodeCatalog` (`node_catalog.go`) | `taskNodeCatalog` (`internal/app/task_node_catalog.go`), over the `relay_nodes` use cases | `internal/app/app.go` |
| `tasks` | `NodeEndpoints` (`node_endpoints.go`) | `taskNodeEndpoints` (`internal/app/task_node_endpoints.go`), over `relay_nodes` `Lookup` | `internal/app/app.go` |
| `tasks` | `RemoteWorktrees` (`worktree_router.go`), `NodeTransfer` (`node_transfer.go`), `NodeResults` (`node_results.go`), `NodeTree` (`node_tree.go`), `NodeEvents` (`node_events.go`) | `host.RelayRemote` (`host/relay_remote.go`, `host/relay_result.go`); `host.NotReady*` when there is no node lookup | `remoteWorktreeHosts` in `tasks/infrastructure/di/tasks_module.go` |
| `tasks` | `NodeBundler` (`node_bundle.go`) | `git.WorktreeAdapter.BundleBase` (`tasks/infrastructure/adapters/outbound/git/bundle.go`) | `StartTask.SetNodeTransfer` |
| `tasks` | `NodeAgents` (`agent_runtime.go`) | `runtime.AgentRuntimeRouter.RunsOnNode` | `StartTask.SetNodeAgents` |
| `tasks` | `NodeAgentTerminal` (`node_agent_terminal.go`) | `nodeAgentTerminal` (`internal/app/bridges.go`), attached to the terminal module's `RemoteTerminals` | `internal/app/app.go` |
| `tasks` | `ResultSyncState` (`result_sync.go`) | the task repository (`persistence`), which embeds it in `TaskRepository` | `tasks_module.go` |
| `terminal` | `RemoteTerminals` (`remote_terminals.go`), `NodeEndpoints` (`node_endpoints.go`) | `remote.Terminals` (`terminal/infrastructure/adapters/outbound/remote/terminals.go`); `terminalNodeEndpoints` (`internal/app/app.go`) | `terminal_module.go`, `internal/app/app.go` |
| `project_tree` | `RemoteWorktreePort` (`remote_worktree.go`) | `nodeWorktreeBridge` (`internal/app/bridges.go`) | `internal/app/app.go` |
| `project_tree` | `RemoteDirectoryReaderPort` (`filesystem.go`) | `taskTreeBridge` (`internal/app/bridges.go`) | `internal/app/bridges.go` |
| `relay_nodes` | `MasterIdentity` (`ports.go`) | `relayMasterIdentity` (`internal/app/relay_identity.go`) | `internal/app/app.go` |

The master's own certificate is loaded once at start (`internal/serverboot/serverboot.go`) and handed to `relay_nodes`, `tasks` and `terminal` as a `relayproto.Identity`.

### Host routing

Use cases do not know whether a task is remote. They call the `outbound.Worktree` port, and the composition root gives them `host.WorktreeRouter` (`internal/modules/tasks/infrastructure/adapters/outbound/host/worktree_router.go`). For each call the router reads the node carried by the context (`outbound.WorktreeNodeOf`, set with `outbound.WithWorktreeNode`):

- No node in the context (a local task, the default): the call runs on the local git adapter, behind the diff cache (`git.NewCachingWorktree`).
- A node ID: `outbound.ResolveNodeWorktree` asks `host.RelayRemote` (`host/relay_remote.go`) for the host of that node. `RelayRemote` dials the node with its pinned fingerprint and returns a `relayWorktree` bound to it.

A node that is unknown or unreachable fails with `werrors.ErrNodeNotReady`; the router never answers "false" for a node it could not ask. `WorktreePath` always computes on this PC. Without a node lookup, `host.NotReadyRemoteWorktrees` refuses every node.

### Data flow

**Start** (`application/start_task.go`)

1. Before the claim, the node is resolved (`ResolveNodeWorktree`): an unknown or unreachable node refuses the start with nothing claimed. Then `checkNodeLaunch` refuses a chat launch (`NodeChatUnsupported`), tasks with several projects or related projects, and an agent that cannot run on nodes (`NodeAgents.RunsOnNode`).
2. The claim `ClaimTaskForStart` (`persistence/queries/tasks.sql`) matches only a row whose `node_id` is the node the task was loaded with.
3. `ensureBaseBranches` checks the base on the master repository, with no node in the context. `transferBases` packs each repository with `PrepareNodeBase` (`application/prepare_node_base.go`) through `BundleBase`, and sends it with `TransferBase` to `/relay/v1/git/bundle`.
4. The node verifies the bundle and fetches it into its cache repository (`internal/irelay/git_handler.go`). `createWorktrees` then runs with `outbound.WithNodeBase` and the node in the context. The node creates the worktree on the task branch and records the base in its cache config (`branch.<name>.iwfbase`), so later diffs need no master state.
5. If steps 3 or 4 fail, the task returns to backlog with the message.

**Run** (`internal/app/bridges.go`, `internal/modules/terminal`)

1. The agent opens in a node terminal: `nodeAgentTerminal` → `remote.Terminals` → `/relay/v1/terminal`. The request carries the program name, its flags and the hook name. The node resolves the program in its own environment and answers `program_not_found` when it is missing (`internal/core/relayproto/terminal.go`).
2. The node installs the hook its open request names, from a registry in `internal/irelay/agent_hooks.go`: `claude` writes the agent's settings under `relay-cache/agent-hooks/<hex of the worktree path>/`, and the hooks call the node's own binary, which appends to `relay-cache/agent-events/<hex>.jsonl`; `pi` (pi and gentle-shell) writes the extension the node embeds (`internal/core/sidechannel`) and sets `IWF_SIDE_CHANNEL` and `GENTLE_SHELL_INTERACTIVE_HOST` in the program's environment. The master sends only the hook name: no path and no environment.
3. `AgentEventProducer` (`internal/irelay/agent_events.go`) tails that file and publishes into the node's `EventHub` (`internal/irelay/events.go`).
4. The master follows `/relay/v1/events` through `RelayRemote.OpenNodeEvents`, and the `NodeEvents` loop hands each event to the tasks event sink.

**Finish** (`application/finish_task.go`)

1. The task moves to `finishing`. `consolidate` commits what the agent left with `CommitAll`, on the node: a work-in-progress commit.
2. For a remote task, `MarkPending` writes `tasks.result_pending_since` before the task moves to `awaiting_review`, so a crash leaves the result marked for the retry.
3. `Sync` runs inline. If it cannot complete, the finish still succeeds, the mark stays set, and the result sync loop completes it later.

**Result sync** (`application/node_result_sync.go`, `host/relay_result.go`)

1. `FetchBranch` downloads the task branch from the node and stores it as `refs/relay/<node>/<task>` (`NodeResultRef`, `ports/outbound/node_results.go`). The master checks the head it received.
2. `Remove` runs with `WithConfirmedHead(head)`. The node deletes the worktree and the branch only while its branch still points at that head.
3. Diff, merge and pin of the task then run on the master copy, through the local adapter. Until the copy exists they fail with `ErrNodeNotReady`.
4. An offline node or a failed copy leaves the task pending. `NodeResultSync.Execute` runs again on each tick of the loop.

### Background loops

Both loops start from `startLoops` in `internal/app/tasks_loops.go`:

- `runResultSyncLoop` runs `NodeResultSync.Execute` every 30 s (`background.ResultSyncTick`, `result_sync_loop.go`). A failure cause is logged once and then kept quiet for 10 minutes (`resultSyncLogInterval`).
- `runNodeEventsLoop` runs `background.RunNodeEvents` (`node_events_loop.go`). It reads the enabled nodes every 30 s (`NodeEventsTick`), keeps one event stream per node, and reopens a stream after a backoff that doubles from 1 s up to 1 min (`NodeEventsBackoffMin` / `NodeEventsBackoffMax`). The backoff restarts once a stream has delivered an event or stayed open for 30 s (`NodeEventsStableStream`).

### Persistence

- `relay_nodes` (`20261224100000_create_relay_nodes.sql`): `id`, `name` and `address` (both `UNIQUE`), the pinned SHA-256 `fingerprint`, `enabled`, `created_at`. A disabled node stays in the table and is never dialed.
- `tasks.node_id` (`20261224110000_add_task_node_id.sql`): nullable `TEXT`, `NULL` meaning this PC. It has no foreign key on purpose: a node can be removed while a backlog task still names it, and the use cases refuse a missing or disabled node.
- `tasks.result_pending_since` (`20261224120000_task_result_pending.sql`): nullable timestamp of a remote result that awaits its master copy; `NULL` means nothing is pending. It is cleared when the task leaves `awaiting_review` and when a finish fails (`ResultSyncState`).
- Master repositories: `refs/relay/<node>/<task>` holds the result copy (`NodeResultRef`). Short-lived `refs/iwf-relay-bundle/*` pins keep a base commit reachable while its bundle is built; stale pins are swept when the next bundle is built.
- The node has no database. Its state is the `relay-cache/` folder and the task worktrees, both inside its roots.

### Security boundaries

- **Pinning both ways.** The node serves TLS with `relayproto.ServerTLS`, which accepts only the master certificate whose fingerprint it was given (`--master-fingerprint`). The master dials with `relayproto.ClientTLS` and accepts only the node fingerprint stored in `relay_nodes`. A fingerprint is the SHA-256 of the certificate DER (`relayproto.FingerprintOf`).
- **Allowed roots.** Every path the node touches goes through `Roots.Resolve` (`internal/irelay/roots.go`). It resolves symlinks and fails with `ErrOutsideRoots` for anything outside the roots. The cache, the uploads and the worktrees all live under a root.
- **Protocol version 3.** `relayproto.ProtocolVersion` (`handshake.go`) is checked at the handshake. A different version is refused with both versions named; the streams answer 426 with the same error.
- **No credentials on the wire.** The wire types carry no credential fields. `internal/core/relayproto/no_credentials_test.go` walks every exported struct by reflection, and `tests/modules/tasks/relay_no_credentials_test.go` checks the requests a master sends.
- **Redaction.** The errors of refreshing a remote (the base refresh before a bundle, `RefreshRemotes` and `refreshRemoteBase`) go through `redactRemoteText` (`git/redact.go`) before they reach the UI or the log, so a URL with credentials never shows. It is a pattern match, not a guarantee: an unescaped `/` in a password and scp-style URLs are not covered. The node has no redaction step of its own.
- **The node runs what the master names.** Inside its roots, a terminal runs whatever program the master asks for. The pinned mutual TLS is the only gate, so only the master should be a client of a node.

### Invariants

- **The claim compares the node.** `ClaimTaskForStart` matches `node_id` against the node the task was loaded with, so a node change between load and claim fails the claim.
- **One finish per task at a time.** `FinishTask` refuses a second finish of a task while the first is in flight (`inFlight`).
- **One step per task on the node worktree.** A result sync, a resume, a new session and a restart for related projects take the same per-task turn (`taskTurns`, `application/task_turn.go`), so a sweep never removes the worktree of a task that is being resumed. Before it removes anything, a sync re-reads the task and skips it when it no longer awaits its result.
- **Confirmed-head removal.** The node deletes a task's worktree and branch only when their head is the one the master confirmed.
- **Fail closed before sync.** Diff, merge and pin of a remote task run only on the synced copy. Before it exists they return `ErrNodeNotReady`, and nothing is pinned or merged.
- **Mark before the status changes.** `result_pending_since` is written before `awaiting_review`, so a crash leaves the result for the retry.

### Known limits

- Every base transfer is a full bundle. `PrepareNodeBase` and `BundleBase` can leave out the commits the node already has, but `start_task` passes none, because the master does not yet record what each node holds.
- Remote tasks run only in terminal (TUI) mode. A chat launch is refused before the claim.
- Events published while the master is disconnected are not replayed.
- The PTY is one file, `internal/irelay/pty/session.go`, built on `github.com/aymanbagabas/go-pty`, which the node uses on Linux, macOS and Windows; there is no separate backend per OS in this package.

## 11. Configuration and data folder

The data folder is resolved by `config.DataDir`: `IWF_HOME` first, then the pointer file written by the settings card, then `~/.iworkflow` (`%USERPROFILE%\.iworkflow` on Windows). Everything below is derived from it and cannot be set separately:

| Path | Content |
|---|---|
| `workspaces.db` | SQLite database |
| `worktrees/`, `attachments/`, `agents-files/`, `cursor-sessions/`, `agy-sessions/` | Task worktrees, task images, `AGENTS.md` library, Cursor and agy session ids |
| `models/` | Speech model (`make model`) |
| `tls/` | Self-signed certificate, created on first use (not used when `IWF_TLS_CERT`/`IWF_TLS_KEY` are set) |
| `relay/` | The master's certificate that nodes pin: `relay-cert.pem` and `relay-key.pem`, created at the first start. The key stays on the master. Its fingerprint is shown in the Relay nodes card (section 10) |
| `logs/` | `iworkflow.log`, rotated and gzip-compressed |

Other variables: the usage bar sources (`IWF_CLAUDE_CREDENTIALS`, `IWF_CLAUDE_USAGE_URL`, `IWF_CODEX_SESSIONS_DIR`), `IWF_ENGRAM_URL`, the agent binaries (`IWF_GENTLE_SHELL_BIN`, `IWF_PI_BIN`, `IWF_CLAUDE_BIN`, `IWF_CURSOR_BIN`, `IWF_AGY_BIN`), `IWF_GENTLE_PI_CONFIG_HOME`, TLS (`IWF_TLS`, `IWF_TLS_PORT`, `IWF_TLS_CERT`, `IWF_TLS_KEY`), logging (`IWF_LOG_LEVEL`, `IWF_LOG_MAX_MB`, `IWF_LOG_BACKUPS`), `IWORKFLOW_ADDR` and `IWF_SUPERVISED`. The full table, with defaults, is in [docs/configuration.md](docs/configuration.md). On Windows the installer stores a custom data folder as the `IWF_HOME` user variable.

A relay node has no `IWF_HOME`. Its folder is `--data-dir` (env `IRELAY_DATA_DIR`, default `~/.irelay`) and holds its own `relay-cert.pem` and `relay-key.pem`. Its other settings are flags with environment fallbacks: `--listen` (default `:9443`), `--name`, `--root` (repeatable, at least one, or `IRELAY_ROOTS` as a path list), `--master-fingerprint`, `--max-bundle-bytes`, `--git-timeout`, `--transfer-timeout`, and `--version`, which prints the protocol version. The node's cache, `relay-cache/`, lives inside an allowed root and holds the cache repositories, the uploads being received, `agent-hooks/` and `agent-events/`. The task worktrees also live inside the roots, and the node keeps no database. [docs/relay.md](docs/relay.md) covers the setup.

### Moving the data folder

`internal/core/datahome` owns the pointer (`data-home`, one absolute path in the per-user configuration folder, written atomically; a corrupt pointer stops the start instead of falling back to an empty default) and the move engine. The `data_home` module only asks for a move: `Mover.Request` validates the destination and writes `move-pending.json` next to the pointer, then the server restarts. The move itself runs in `internal/serverboot/movehome.go`, **before the log and the database are opened**, so nothing writes to the folder while it is copied. Steps: fold the SQLite WAL, scan the folder (without following links), copy to `<dest>.iwf-moving` (fsync per file, absolute links into the old folder rebased), verify the tree, rewrite `tasks.worktree_path` and `agents_files.path` in the copied database and compare it with the original (integrity check, row counts), rename the copy into place, run `git worktree repair` per repository (otherwise the next `git worktree prune` would forget the moved worktrees), write the pointer, delete from the old folder only what the new one also holds. A failure before the pointer switch leaves the old folder untouched (the repaired worktree links are pointed back and the copy removed); the outcome is kept in `move-result.json` and shown in the card. A crash at any point is resumed at the next start from the markers (`move-pending.json`, `.iwf-move-complete` in the copy, the pointer). The desktop shell treats the `data folder move:` log lines as signs of life, so a long copy does not trip its start timeout.

## 12. Testing

| What | Where | How |
|---|---|---|
| Use cases | `*_test.go` next to the code | Table-driven, mocked outbound ports |
| SQL adapters | `tests/modules/<feature>/` | Temporary SQLite per test with the embedded migrations |
| Handlers and DTOs | next to the handler | `httptest`: DTO ↔ domain, domain error → HTTP status and fragment |
| Runtime codecs | `runtime/*/` (+ `testdata/`) | Protocol mapping with recorded lines and fake processes |
| Browser JS | `web/static/js/` | `node --test` |
| UI | `end2end/` | Playwright against the Go server (`make e2e`) |
| Desktop launcher | `electron/test/` | `node --test` (`npm test` in `electron/`) |
| Relay mode | `tests/modules/relay/`, `tests/modules/tasks/relay_*_test.go`, `tests/modules/terminal/remote_*_test.go`, `tests/modules/project_tree/remote_task_test.go`, `internal/irelay/`, `internal/core/relayproto/` | Real processes, then unit tests (see below) |

Each feature keeps its port mocks in `mocks_test.go`. Run Go tests with `-p 2` and one module at a time while iterating.

### Relay tests

| What | Where |
|---|---|
| Two real processes | `tests/modules/relay/two_process_test.go` runs the `irelay` binary (built once by `TestMain` in `helpers_test.go`) against the master: pinning and refusals, bundle to worktree, live diff, terminal, result sync with confirmed removal, and retry when the node comes back |
| Tasks on a node | `tests/modules/tasks/relay_*_test.go` (start, live diff, events, result sync and recovery, no credentials) |
| Terminals on a node | `tests/modules/terminal/remote_terminal_test.go`, `tests/modules/terminal/remote_agent_program_test.go` |
| File tree of a node task | `tests/modules/project_tree/remote_task_test.go` |
| Node and protocol units | `internal/irelay/...`, `internal/core/relayproto/...`, `cmd/irelay/...` |
| Settings card and node selector in the browser | `end2end/go/relay_nodes.e2e.cjs`; `end2end/go/run_go.sh` builds `irelay` and sets `IWF_E2E_IRELAY_BIN` |
| No credentials | `internal/core/relayproto/no_credentials_test.go`, `tests/modules/tasks/relay_no_credentials_test.go` |

```bash
make irelay                                    # node binary into bin/ (make irelay-cross: the release targets)
go test -p 2 -count=1 ./internal/irelay/... ./internal/core/relayproto/... ./cmd/irelay/...
go test -p 2 -count=1 ./tests/modules/relay/...   # builds irelay itself; skipped without the go toolchain
go test -p 2 -count=1 ./tests/modules/tasks/... ./tests/modules/terminal/... ./tests/modules/project_tree/...
make e2e FILTER=relay_nodes
```

The two-process and browser suites have only run on Linux so far. The macOS and Windows builds are not exercised by them.

## 13. Commands and adding a feature

```bash
make generate     # templ + sqlc + tailwind (run after touching .templ, SQL or CSS)
make dev          # server with the .env of the working folder, https://127.0.0.1:3000
make test         # go test -p 2 ./... plus the packaging script tests
make vet lint     # go vet and golangci-lint
make e2e          # Playwright suites (FILTER=<name> to pick one)
make dist         # release package in dist/;  make electron-build for the installer
make irelay       # relay node binary into bin/ (make irelay-cross: the release targets)
```

To add a feature:

1. Create `internal/modules/<feature>/` with the layout of section 3; keep domain and application free of `net/http`, `chi`, `templ`, `database/sql` and generated code.
2. Define outbound ports in the domain, one use case per action, and the adapters in `infrastructure`.
3. Wire it in `infrastructure/di/<feature>_module.go` (`NewModule(deps)` + `Routes`) and add it to `internal/app/app.go`.
4. Add a migration (`Up` and `Down`) and its queries; run `make generate`.
5. Write the tests of section 12, including a Playwright test for the use case in the browser.
6. Finish with `gofmt -l .` (empty), `go vet ./...`, `golangci-lint run` and the tests of the packages touched.
