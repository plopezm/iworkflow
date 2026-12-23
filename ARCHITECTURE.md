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
10. [Configuration and data folder](#10-configuration-and-data-folder)
11. [Testing](#11-testing)
12. [Commands and adding a feature](#12-commands-and-adding-a-feature)

---

## 1. Overview

iworkflow is a self-hosted web app that launches AI coding agents in parallel. Each task runs an agent in its own **git worktree**; the user reviews the diff and merges or discards it.

- **Backend:** Go, `net/http` + `chi`. One binary (`cmd/iworkflow`), no CGO except the optional speech recognizer (`sherpa` build tag).
- **UI:** server-side rendering with `templ`, interactivity with `htmx`, Tailwind CSS. Own JavaScript only where htmx does not reach (terminal, editor, diffs, dock), always under `web/static/`.
- **Data:** SQLite (`modernc.org/sqlite`, pure Go) through `sqlc`-generated queries; `goose`-style SQL migrations embedded in the binary.
- **Real time:** SSE for task events and refreshes, WebSocket for terminals.
- **Desktop:** `electron/` wraps the same server in a window; it is a shell, not a second implementation.

## 2. Repository layout

```text
cmd/iworkflow/          main, flags, HTTPS listener (secure.go), log setup
internal/
  app/                  composition of all modules, router, shell, cross-module bridges
  core/                 transversal code; never imports internal/modules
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

Outbound ports (interfaces) live in `domain/ports/outbound/` and are implemented in `infrastructure`; inbound ports exist only when a use case needs an explicit contract. Modules never import each other: what one needs from another is exposed through a domain port and mapped in `internal/app` (see `internal/app/bridges.go`). All I/O methods take `context.Context` first, and time and ids are injected.

## 4. Startup and composition root

```mermaid
flowchart LR
  main["cmd/iworkflow/main.go"] --> env[".env + log setup"]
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
- **Ports** (`domain/ports/outbound`): `TaskRepository`, `TaskGraphRepository`, `AgentRuntime`, `Worktree`, `AgentCatalog`, attachments, events, related projects.
- **Use cases** (`application`): one file each, e.g. `create_task`, `finish_task`, `discard_task`, `add_task_dependency`, `get_task_graph`, `prune_merged_tasks`.
- **Inbound** (`infrastructure/adapters/inbound`): handlers per resource (board, detail, diff, form, composer, files, graph, subagents), `sse.go` for the live stream and `dto/`.
- **Outbound** (`infrastructure/adapters/outbound`): `persistence` (sqlc), `git` (worktrees and merge), `runtime/{pi,claude,cursor,agy}`, `events`, `files`, `storage`, `probe`.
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
| Router | `runtime/agent_runtime_router.go` | Delegates through an optional interface. An adapter that does not implement `BtwRuntime` makes `Ask` return `ErrBtwUnsupported`; `AgentRuntime` is not widened |
| `application.Btw` | `application/btw.go` | In-memory manager: one thread per task, one streaming turn at a time, `Snapshot` returns copies. Each fork runs in a goroutine it owns; `Discard` cancels it and waits; `forget` does the same and then deletes the stored questions (on `OnSessionDropped`: discard, reset to backlog, new session); `Close` runs on shutdown (`CloseBtw`, before `StopAgents`). A follow-up carries the last 6 answered turns, answers cut at 2000 runes |
| Handlers | `inbound/btw_handlers.go` | `POST /tasks/{id}/btw` (field `message`) asks and answers the thread; `GET` answers the thread, or the empty placeholder; `DELETE` discards it. Refusals are 400 (bad question), 404 (no task), 409 (no capability, task not runnable, busy) or 500 (unexpected, logged, generic text) |
| Capability | `models.AgentCapabilities.Btw` | Only the claude adapter sets it. Without it the composer offers no btw mode (`CanBtw`). The composer has no btw button: Alt+B and a leading `/btw ` enter the mode |
| Store | `persistence/task_btw_question_repository.go`, migration `20261222100000_create_task_btw_questions.sql` | Table `task_btw_questions`: one row per question, written when it is asked (streaming) and ended once with its answer or failure. Rows cascade with their task, and a discard, a reset to backlog or a new session deletes them (`DeleteByTask`, through `forget`). At start-up the rows a restart left streaming are failed (`ReconcileInterrupted`) |
| List and answers | `inbound/btw_questions_handlers.go`, `presentation/components/btw_questions.templ` | Dock tabs `/tasks/{id}/questions` (one card per question) and `/tasks/{id}/questions/{qid}` (the answer). The ask box posts to `POST /tasks/{id}/questions-ask`; the btw entry of the actions is `GET /tasks/{id}/btw-entry`. A question accepted by any ask answers `HX-Trigger: btw-questions-changed`, which the list and the entry refresh on |

The thread is drawn by `BtwSlot`, a sibling of the transcript container and not a child of it: the transcript morph-refreshes on every activity and would remove it. While a turn streams, the thread polls `GET` every 600 ms (`hx-sync="this:replace"`, `hx-swap="morph:outerHTML"`). `web/static/js/btw.js` keeps the disclosure state and the text selection through each morph and handles keys, copy and the move of an answer; questions, answers and discards are always server requests. The detail page restores the thread from `Snapshot` on reload.

The list and its answers are read from the store, not from the thread: `Btw.Questions` lists them newest first and `Btw.Question` reads one (a question of another task is not found). The answer tab reads the live text of its turn while the thread holds it, because the store keeps the answer only when it ends. The list and the entry refresh on the task stream and on `btw-questions-changed`; they poll every 600 ms only while an answer streams.

## 6. Agent runtimes

Every runtime implements the `AgentRuntime` port and declares its capabilities honestly (dialogs, resume, model selection, thinking levels, steer, follow-up, subagents, btw side questions). `runtime/agent_runtime_router.go` picks the adapter by runtime id; `runtime/agent_process.go` holds what child-process agents share (login shell with `exec`, clean environment, resource limits, supervised stop).

| Runtime | Binary | Protocol | Notes |
|---|---|---|---|
| `gentle-shell`, `pi` | `IWF_GENTLE_SHELL_BIN`, `IWF_PI_BIN` | JSONL RPC (`runtime/pi`) | Full capabilities, including steer, follow-up and subagent activity (`gentle-agents` widget). |
| `claude` | `IWF_CLAUDE_BIN` | `claude -p` stream-json over stdio (`runtime/claude`) | Permission prompts become dialogs; launched with `acceptEdits`; reads the worktree's `AGENTS.md`. Models are static aliases. The only runtime with btw side questions (section 5). |
| `cursor` | `IWF_CURSOR_BIN` | ACP, JSON-RPC 2.0 (`runtime/cursor`) | The session id of each task is stored in `$IWF_HOME/cursor-sessions/<task>` to resume with `session/load`; the model list comes from the agent. |
| `agy` | `IWF_AGY_BIN` | ACP, JSON-RPC 2.0 (`runtime/agy`) | The session id of each task is stored in `$IWF_HOME/agy-sessions/<task>` to resume with `session/load`; the model list comes from the agent over ACP. Supports thinking levels. |

Each codec translates between the runtime's wire format and the domain `AgentCommand` / `AgentEvent` types, so the use cases and the UI do not know the protocol.

**Adding an agent:** implement `AgentRuntime` in `runtime/<agent>/`, register it in the router with its runtime id, add the variant to `AgentRuntime` in `agent_settings` (and its binary or model catalog), and test it with a fake process (`tests/fixtures/`) plus protocol-mapping tests. Domain, use cases and UI do not change.

## 7. Persistence

- SQLite file `$IWF_HOME/workspaces.db`, opened by `internal/core/db` in WAL mode with a busy timeout. Migrations are SQL files in `internal/core/db/migrations/`, embedded and applied at startup (`-- +goose Up` / `Down`); `goose redo` must work for every new one.
- Each module owns its schema access: queries live in `persistence/queries/*.sql`, `persistence/sqlc.yaml` configures `sqlc`, and the generated code goes to `persistence/gen/`. Repositories map rows to domain models; generated types never leave the package. No SQL is built by string concatenation.
- Files that do not belong in the database live in the data folder: task worktrees, attachments, the `AGENTS.md` library, Cursor session ids and the speech model.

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
| `terminal` | PTY terminals (`creack/pty`) streamed over WebSocket. |
| `agent_settings` | Per-workspace runtime, model, thinking and limits. |
| `agents_files` | `AGENTS.md` library and installation into a workspace. |
| `project_tree` | File tree, editor, git status/stage/commit of a project. |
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

| `internal/core` package | Purpose |
|---|---|
| `config`, `env` | Process configuration (`.env`, `IWF_*`) and child-process environment. |
| `db`, `logfile`, `logx` | SQLite and migrations; size-rotated log; `slog` helpers. |
| `web`, `components`, `site`, `browser` | `Module` contract, middlewares, shared templ components, static assets, browser contract. |
| `listen`, `tlsx`, `launch`, `restart` | Bind address, TLS, flags and opening the browser, supervised restart. |
| `gitx`, `process`, `linediff` | git CLI runner, process-tree kill, per-line change marks. |
| `datahome`, `sidechannel` | Data-folder pointer and move engine (section 10); translation of an agent's hooks into neutral lifecycle events for Terminal mode (`claude_hook.go`), shared by the hidden hook command and the terminal runtime. |
| `dock`, `i18n`, `markdown`, `urlpath`, `refresh`, `notify` | Workspace shell, locales, safe Markdown, URL paths, change notices. |

## 10. Configuration and data folder

The data folder is resolved by `config.DataDir`: `IWF_HOME` first, then the pointer file written by the settings card, then `~/.iworkflow` (`%USERPROFILE%\.iworkflow` on Windows). Everything below is derived from it and cannot be set separately:

| Path | Content |
|---|---|
| `workspaces.db` | SQLite database |
| `worktrees/`, `attachments/`, `agents-files/`, `cursor-sessions/`, `agy-sessions/` | Task worktrees, task images, `AGENTS.md` library, Cursor and agy session ids |
| `models/` | Speech model (`make model`) |
| `tls/` | Self-signed certificate, created on first use (not used when `IWF_TLS_CERT`/`IWF_TLS_KEY` are set) |
| `logs/` | `iworkflow.log`, rotated and gzip-compressed |

Other variables: the usage bar sources (`IWF_CLAUDE_CREDENTIALS`, `IWF_CLAUDE_USAGE_URL`, `IWF_CODEX_SESSIONS_DIR`), `IWF_ENGRAM_URL`, the agent binaries (`IWF_GENTLE_SHELL_BIN`, `IWF_PI_BIN`, `IWF_CLAUDE_BIN`, `IWF_CURSOR_BIN`, `IWF_AGY_BIN`), `IWF_GENTLE_PI_CONFIG_HOME`, TLS (`IWF_TLS`, `IWF_TLS_PORT`, `IWF_TLS_CERT`, `IWF_TLS_KEY`), logging (`IWF_LOG_LEVEL`, `IWF_LOG_MAX_MB`, `IWF_LOG_BACKUPS`), `IWORKFLOW_ADDR` and `IWF_SUPERVISED`. The full table, with defaults, is in [docs/configuration.md](docs/configuration.md). On Windows the installer stores a custom data folder as the `IWF_HOME` user variable.

### Moving the data folder

`internal/core/datahome` owns the pointer (`data-home`, one absolute path in the per-user configuration folder, written atomically; a corrupt pointer stops the start instead of falling back to an empty default) and the move engine. The `data_home` module only asks for a move: `Mover.Request` validates the destination and writes `move-pending.json` next to the pointer, then the server restarts. The move itself runs in `cmd/iworkflow/movehome.go`, **before the log and the database are opened**, so nothing writes to the folder while it is copied. Steps: fold the SQLite WAL, scan the folder (without following links), copy to `<dest>.iwf-moving` (fsync per file, absolute links into the old folder rebased), verify the tree, rewrite `tasks.worktree_path` and `agents_files.path` in the copied database and compare it with the original (integrity check, row counts), rename the copy into place, run `git worktree repair` per repository (otherwise the next `git worktree prune` would forget the moved worktrees), write the pointer, delete from the old folder only what the new one also holds. A failure before the pointer switch leaves the old folder untouched (the repaired worktree links are pointed back and the copy removed); the outcome is kept in `move-result.json` and shown in the card. A crash at any point is resumed at the next start from the markers (`move-pending.json`, `.iwf-move-complete` in the copy, the pointer). The desktop shell treats the `data folder move:` log lines as signs of life, so a long copy does not trip its start timeout.

## 11. Testing

| What | Where | How |
|---|---|---|
| Use cases | `*_test.go` next to the code | Table-driven, mocked outbound ports |
| SQL adapters | `tests/modules/<feature>/` | Temporary SQLite per test with the embedded migrations |
| Handlers and DTOs | next to the handler | `httptest`: DTO ↔ domain, domain error → HTTP status and fragment |
| Runtime codecs | `runtime/*/` (+ `testdata/`) | Protocol mapping with recorded lines and fake processes |
| Browser JS | `web/static/js/` | `node --test` |
| UI | `end2end/` | Playwright against the Go server (`make e2e`) |
| Desktop launcher | `electron/test/` | `node --test` (`npm test` in `electron/`) |

Each feature keeps its port mocks in `mocks_test.go`. Run Go tests with `-p 2` and one module at a time while iterating.

## 12. Commands and adding a feature

```bash
make generate     # templ + sqlc + tailwind (run after touching .templ, SQL or CSS)
make dev          # server with the .env of the working folder, https://127.0.0.1:3000
make test         # go test -p 2 ./... plus the packaging script tests
make vet lint     # go vet and golangci-lint
make e2e          # Playwright suites (FILTER=<name> to pick one)
make dist         # release package in dist/;  make electron-build for the installer
```

To add a feature:

1. Create `internal/modules/<feature>/` with the layout of section 3; keep domain and application free of `net/http`, `chi`, `templ`, `database/sql` and generated code.
2. Define outbound ports in the domain, one use case per action, and the adapters in `infrastructure`.
3. Wire it in `infrastructure/di/<feature>_module.go` (`NewModule(deps)` + `Routes`) and add it to `internal/app/app.go`.
4. Add a migration (`Up` and `Down`) and its queries; run `make generate`.
5. Write the tests of section 11, including a Playwright test for the use case in the browser.
6. Finish with `gofmt -l .` (empty), `go vet ./...`, `golangci-lint run` and the tests of the packages touched.
