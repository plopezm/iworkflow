# Go-mode e2e runner

`end2end/go/run_go.sh` runs the browser e2e suite against the Go server (`cmd/iworkflow`) with fake
agents and no model use. It builds the server, starts it on a free port with an isolated `HOME`,
database and worktrees in a temporary directory (never `~/.iworkflow`), starts the Jira and GitLab
mocks, and runs the scripts in Go mode (`IWF_E2E_TARGET=go`).

## Requirements

- `go`, `node`, `python3`, `git`, `curl`.
- `tailwindcss` (`make tools`). `web/static/app.css` is a git-ignored build artifact; the runner builds it when it is
  missing and stops with a clear message when `tailwindcss` is not installed. Without the CSS no Tailwind class applies
  (hidden dock panels stay visible), so board tests fail with "strict mode violation" on `board-list`.
- Playwright and a browser already installed. Nothing is installed by the runner.
  - `PLAYWRIGHT_MODULE` defaults to `/home/pablolm/.cache/playwright-shared/node_modules/playwright`.
  - `PLAYWRIGHT_BROWSERS_PATH` defaults to `~/.cache/ms-playwright`.
  - `SMOKE_CHROMIUM_PATH` is optional, for an explicit Chromium binary.

## Commands

| What | Command |
|---|---|
| Whole Go suite, in parallel shards (default 3) | `end2end/go/run_go.sh` or `make e2e` |
| Whole Go suite, 2 shards | `IWF_E2E_SHARDS=2 end2end/go/run_go.sh` or `make e2e IWF_E2E_SHARDS=2` |
| Whole Go suite, one server (sequential) | `IWF_E2E_SHARDS=1 end2end/go/run_go.sh` |
| One module (name substring) | `end2end/go/run_go.sh workspaces` (or `make e2e FILTER=workspaces`) |
| Standalone smoke scripts, one server | `IWF_E2E_SCRIPTS="end2end/dock_smoke.cjs end2end/tab_state_smoke.cjs" end2end/go/run_go.sh` |
| Node unit steps first (no server needed) | `IWF_E2E_UNIT=1 end2end/go/run_go.sh ...` |
| Unit steps only, without a server | `node --test web/static/js/` |
| Terminal keys and touch scroll unit test (29 tests, no server) | `node --test end2end/terminal_keys_test.mjs` |

Module filters match the module name or file name. `workspaces` runs `go/workspaces.e2e.cjs` only.

In Go mode the runner uses `end2end/go/<module>.e2e.cjs` when it exists. A root module with the same
name is replaced. Root modules without a Go copy still run, so their failures show the gaps.
`settings`, `terminal`, `tasks`, `jira` and `agents_files` are root modules.

## Parallel shards

The suite runs in shards, in parallel, from one command. Each shard is a child run of `run_go.sh` with its own
server, database, `HOME`, worktrees, mocks (Jira, GitLab, usage, fake model, fake MCP, fake Engram), ports, run
directory and scratch directory. The parent builds `iworkflow` and `irelay` once and the shards run those binaries.

- `IWF_E2E_SHARDS=<n>` sets the number of shards. The default is 3. `IWF_E2E_SHARDS=1` runs the whole suite in one
  server, as the suite ran before the shards. A shard with no module is not started, so a filter that matches fewer
  modules than shards starts fewer shards.
- `IWF_E2E_SCRIPTS` (standalone smokes) always runs in one server, whatever `IWF_E2E_SHARDS` says. The runner prints a
  note when the shard count is not used.
- Module filters (`run_go.sh <name>`, `make e2e FILTER=<name>`) select the modules first and the selected modules are
  split over the shards.
- Ctrl-C (or TERM to the parent) stops every shard: each shard closes its browser, stops its server and mocks and
  removes its scratch directory. The parent waits 30 s for them and then kills the process groups. The run exits 130.

### How the modules are split

`end2end/go/shards.cjs plan <n> [filter...]` prints the split; the runner calls it with the same arguments:

- Each module has a weight: its recorded duration in `end2end/go/shard_timings.json` (milliseconds, the sum of its tests).
  A module without a recorded duration is estimated from its test count times the average cost of the recorded tests.
  Modules merged into new files, and the files that are not recorded yet, keep a sane estimate until the next recording.
- Modules in `SAME_SHARD` (in `shards.cjs`) are one unit and always run in the same shard. They share state that outlives one
  suite: the Jira mock keeps its issues and links until a suite resets it (`/_reset`), and the launchers of "Abrir con"
  are global to the server. When a new module shares such state, add it to its group there.
- The units go to the lightest shard, longest first (ties to the lower shard). The same modules, timings and shard
  count always give the same split.
- Each shard runs its modules in the run order of the suite: `workspaces` first, then the others by name. A shard that
  holds `workspaces` runs it first on its empty database.
- Every shard has its own database. A module that reads data another module leaves behind must be in the same group
  (see `SAME_SHARD`), or set that data up itself.

To refresh the recorded durations after a full run: `node end2end/go/shards.cjs record <run-dir>`. It replaces the
entries of the modules that ran and keeps the others.

### Results and logs

The run directory (`IWF_E2E_RUN_DIR`, default `/tmp/iwf-e2e-go-runs/<stamp>-<pid>`) has one directory per shard:

- `shard-<n>/runner.log`: the runner output of the shard (the same text shown on the terminal for one server).
- `shard-<n>/server.log`, `jira_mock.log`, `gitlab_mock.log` and the other mock logs of the shard.
- `shard-<n>/results.json`: the modules and tests of the shard with their status, time and errors. The merge reads it.
- `shard-<n>/exit`: the exit status of the shard. `shard-<n>/stdout.log`: what the shard printed.

The parent prints one merged summary: each shard with its passed and failed tests, its wall time and its log, the
failed tests with their first error lines, and the total. The exit status is nonzero when a shard exits with an error, produces
no results, or a test fails. No test is retried.

### Measured (T2)

Full Go suite, 744 tests in 145 modules. Times are the slowest shard (the run ends with it); the sequential baseline before the
per-test limit (T1) summed 5967 s of tests (`20270101-180527-1646224`).

| Run | Slowest shard | Result | Notes |
|---|---|---|---|
| 2 shards, before the last fixes | 2389 s | 743/744 | `resúmenes` (Mon–Fri range on a Saturday) failed; fixed after the module had loaded |
| 3 shards (default) | 1671 s | 741/744 | `buscador` and `finish_task` (load timing, fixed and re-run: pass); `resúmenes` with the agent (see Open) |

Memory in the 3-shard run (sampled during the run, the machine also ran other sessions): 5.2 to 6.6 GB of 15.8 GB used. Each
shard had about 1.7 GB of Chromium and 1.7 GB of test runner processes across its browser contexts, and a server of 70 to
90 MB; one server reached about 2 GB in a sample, during the transcription test.

### Open

- `resúmenes: al generar con el agente activado se ejecuta el agente, el modelo y el esfuerzo elegidos` fails in the last three
  runs (3-shard and alone), at the 180 s per-test limit. The summary job waits about three minutes on one agent run, which
  ends with exit 0 only at that point; the file never gets the agent's line. It passed in the 2-shard run before the
  weekend fix of the no-agent scenario (`summaries.e2e.cjs`, `rangeReachesToday`). The link between the two is not proven.

### Known limits of the split

- The shards share the screenshot folders that some suites write under `/tmp` (for example `/tmp/iwf-e2e-screenshots`):
  they only write there, and no suite reads them back, so two shards writing the same file name at once is not a failure.
- The ports come from `free_port`, which binds and releases a port. Two shards can pick the same one in principle; the
  server of the second one then fails to start and its shard reports it.

## Time limits and timing report

Each test has a time limit (`IWF_E2E_TEST_TIMEOUT_MS`, default 180000 ms). A test over its limit fails on its own: its context
is closed and the run goes on. No test is retried. Every page wait defaults to 30 s (`SMOKE_TIMEOUT_MS` overrides it). The runner
ends with a timing report: the wall time, the slowest tests and the slowest modules (the sum of their tests).

`ctx.goto(path)` opens a page and waits until htmx has no request, settle or swap in flight (`waitReady` in `harness.cjs`).
A test that holds a request of the page open (`page.route`) or checks a page while its load is still slow calls
`ctx.goto(path, { ready: false })`: it returns once the document has loaded. Without it the readiness wait blocks on the
request the test holds, and the page times out.

## Run directory and logs

Every run keeps its evidence in a run directory, printed on exit as `▶ run logs kept in: <dir>`:

- `runner.log`: the runner or smoke output (the same text shown on the terminal).
- `server.log`: the server's stdout and stderr.
- `jira_mock.log`, `gitlab_mock.log`: the mocks.

The default is `/tmp/iwf-e2e-go-runs/<timestamp>-<pid>`. Set `IWF_E2E_RUN_DIR` to choose another
directory. Logs are copied before the scratch directory is removed, so failing runs keep them.

The runner starts the server with `IWF_LOG_LEVEL=debug`, so `server.log` has one `request` line per
HTTP request (method, path, status, duration; the query string is left out because it can carry the
access token). Without that variable the server logs at info level and prints no request lines.

## Standalone smokes

The smokes in `end2end/*_smoke.cjs` run one by one with `IWF_E2E_SCRIPTS`. The runner sets:

- `SMOKE_BASE_URL`, the server URL.
- `SMOKE_REPO`, a git repo that the script registers as a workspace. It depends on the script:
  `git_changes`, `tab_state` and `background_jobs` each use their own repo, `ui_smoke`, `stale_dialog`,
  `terminal_keys` and `terminal_reconnect` each have one too (the server refuses a second workspace on the same
  root), and the rest use the terminal repo.
- `SMOKE_WORKTREES`, the server's worktrees directory (`worktrees` under the server's `IWF_HOME`). Needed by
  `git_changes_smoke.cjs` to find the agent's worktree.
- `lang_shim.cjs` preloaded, which sets the language cookie the smokes do not set.

## Fake Engram

`run_go.sh` reserves a port for a fake Engram API and starts the server with `IWF_ENGRAM_URL` pointing at it
(the server runs under `env -i`, so the variable is passed explicitly). It also exports the same URL to the suites as
`IWF_E2E_ENGRAM_URL`. The `engram` suite starts the fake on that port; every other suite sees Engram as not available,
which is what they would see with the default address.

- `redesign.e2e.cjs`: PWA head (manifest and icons), sidebar header and current page, board of a
  workspace with two seeded tasks, status badges. Run it alone with `end2end/go/run_go.sh redesign`.
- `engram.e2e.cjs`: the Engram chip of the Workspaces screen and the collapsed Memory panel of a task, against the
  fake. The fake records every request, and the suite checks that only GET reached it. Run it alone with
  `end2end/go/run_go.sh engram`. Its tests run in order: the last one stops the fake.

## Usage bar (usage_limits)

`end2end/go/usage_limits.e2e.cjs` covers the usage bar in the sidebar footer. Run it alone with
`end2end/go/run_go.sh usage_limits`.

- `end2end/usage_mock.cjs`: fake Claude usage API on `USAGE_MOCK_PORT` (`GET /api/oauth/usage`, `/_health`). It
  answers 401 unless the request carries `Authorization: Bearer <token>` and `anthropic-beta: oauth-2025-04-20`.
  It returns Claude 13 % (5 h, resets in about 2 h 10 min) and 25 % (week, resets in 3 days).
- The runner writes a fake `$WORK/home/.claude/.credentials.json` (mode 600) and a Codex rollout under
  `$WORK/home/.codex/sessions/2026/11/15/rollout-e2e.jsonl` with 75 % (5 h) and 95 % (week). The server reads them
  through `IWF_CLAUDE_CREDENTIALS`, `IWF_CLAUDE_USAGE_URL` (pointing at the mock) and `IWF_CODEX_SESSIONS_DIR`.
- `SMOKE_SCREENSHOT_DIR` is set by the runner to `<run dir>/screenshots` (default `/tmp/iwf-e2e-screenshots` when
  the suite runs without the runner). The suite saves `usage-bar.png` and `usage-sidebar-full.png` there and prints
  their absolute paths.

## Workspace colors (workspace_colors)

`end2end/go/workspace_colors.e2e.cjs` covers the optional palette color of a workspace: the radio picker of the
registration and edit forms, the `.ws-chip` pill in the workspaces list, the board sidebar, the dashboard task badge, and
the tint of the pill in light, dark and the `ocean` palette. It registers its own repo (`REPO_WORKSPACE_COLORS`, created by
`run_go.sh`). Run it alone with `end2end/go/run_go.sh workspace_colors` (or `make e2e FILTER=workspace_colors`). It saves
`workspace-colors-*.png` into `SMOKE_SCREENSHOT_DIR` (the run directory) and prints their absolute paths.

## Model catalog (agent_model_catalog)

`end2end/go/agent_model_catalog.e2e.cjs` covers the model catalog snapshot (odd/tasks/model-catalog-snapshot.md, T6): the
models of the runtime are stored by the background refresh and the bar and the task form read the stored list. Run it alone
with `end2end/go/run_go.sh agent_model_catalog`. It covers the boot refresh (the list reaches the Modelo select), the loading
state ("Cargando modelos…" without a full reload), a failed refresh that keeps the list and shows the notice, the refresh
button that clears it, and the loading state of the task form.

- The fake agents answer `--list-models` through `tests/fixtures/fake_models.sh` (`smoke_gentle_shell.sh` and `smoke_pi.sh`
  run it for that one argument; every other call is unchanged). It reads `$HOME/fake-models/`, the server's isolated HOME:
  `mode` (`ok` by default, `fail` exits 3 with an error on stderr, `slow` sleeps `delay` seconds first), `models` (one
  `provider model` row per line; default `anthropic fake-alpha` and `anthropic fake-beta`) and `delay` (default 4 s; the
  server gives a listing 10 s). The suite writes these files; no network or model is used.
- The periodic refresh runs every 5 minutes, so the suite drives the state with the bar's refresh button and with a POST to
  `/agent-settings/models/refresh` (the button's endpoint).
- The bar and the task form show "Cargando modelos…" only while the runtime has no stored list. The suite removes the stored
  row of `gentle-shell` from `agent_model_catalog` (`IWF_E2E_DB_PATH`, through python3 `sqlite3`) to get that state, then lists
  again. The row is written back by that listing.
- `agent_settings.e2e.cjs` `list_model_options` now expects the fake's `fake-alpha` in the Modelo select. Before this the
  fakes printed their TUI banner on `--list-models`, which the parser read as a model, so the test passed on that row.

## Content search (content_search)

`end2end/go/content_search.e2e.cjs` covers the content search of the project tree: the tree filter (matches per file,
the `cs`/`re`/`ww` toggles, a broken regex, clearing the box), the jump from a hit to the open file (query, counter,
highlight and scroll to the line), the arrows, Enter and F3 with wrap-around, Ctrl+F and Escape, and the viewer's own
search leaving the tree untouched. Each test registers its own repo under the run's temporary directory. Run it alone
with `end2end/go/run_go.sh content_search`.

## Terminal prompts (agent_terminal_prompts)

`end2end/go/agent_terminal_prompts.e2e.cjs` covers the first prompt and the session of a task in terminal mode. Run it alone
with `end2end/go/run_go.sh agent_terminal_prompts`. The fake agents print what they receive into the xterm, so the cases
read the terminal text:

- A first prompt that starts with `@` reaches the agent with one leading space (the args line shows `--  @...`). The
  pi banner `FAKE-TUI:` prints the side-channel path instead of the prompt (`fake_agent.py` does not skip the value of
  `-e`), so the case reads the args line.
- An image attached to the first prompt is written to the task's `-images` folder and its path joins the prompt.
- An idle terminal task offers no Sesión nueva and the endpoint refuses it, leaving the terminal view as it was.
- A claude task with a related project launches the TUI (`tests/fixtures/fake_claude.py` without `-p`) with `--add-dir`
  for that folder.
- A first prompt that starts with `@<label>:<path>` of a related project reaches claude as a message (one leading
  blank, shown by the `FAKE-TUI first=` line of the fake) together with the related-projects section that maps the
  label to the folder; the app does not rewrite the reference, the model resolves it.

The case that stores Terminal puts Chat back in a `finally` block.

`end2end/go/run_go.sh terminal_notice_toast` covers the notices of a terminal task (odd/tasks/modo-tui.md, T19). The fake
claude TUI writes the notice `Aviso de prueba` to the events file of its `--settings` hooks, three seconds after its
banner (the delay leaves the task page time to open its stream). The case checks that the toast reaches the task page and
a board page that was already open, prefixed with the task title, and that it disappears by itself.

## Node unit steps

`IWF_E2E_UNIT=1` runs one Node step before the server starts:

- `node --test web/static/js/`. This is the gate: a failure stops the run. It covers the browser helpers
  of the Go module, including `follow_bottom.js` (`web/static/js/follow_bottom_test.mjs`). It needs no DOM shim.

The legacy `end2end/follow_bottom_test.mjs` is no longer run: it imported `src/core/follow_bottom.js`, which no longer
exists (the Rust tree was removed). Its seven cases are covered one-to-one by `web/static/js/follow_bottom_test.mjs`,
which also tests `resetToBottom`. The `dom_shim.mjs` it needed is no longer used by the runner.

## Status of the scripts (measured on the current tree)

Full suite (`end2end/go/run_go.sh`), per module, first run of the audit (before) and the last full run (after):

| Module | Before (pass/fail) | After (pass/fail) | What was wrong |
|---|---|---|---|
| `workspaces` | 1 / 7 | 8 / 0 | Registration moved to `/workspaces/new`; the `+` button and `#modal-panel` locators |
| `agents_files` 4/4 → 8/0, `board_live_sidebar` 0/1 → 1/0, `board_refresh` 3/1 → 4/0, `board_tabs` 0/1 → 1/0, `diff_report` 0/1 → 1/0, `git_changes` 0/1 → 1/0, `jira` 12/4 → 16/0, `project_tree` 0/9 → 9/0, `stale_dialog` 0/4 → 4/0, `submit_progress` 0/3 → 3/0, `task_attachments_lightbox` 0/2 → 2/0, `task_composer` 0/5 → 5/0, `task_form_paste` 0/3 → 3/0, `task_hooks` 5/4 → 9/0, `task_hooks_strip` 0/4 → 4/0, `terminal` 1/5 → 6/0, `terminal_shell` 5/1 → 6/0, `transcription` 0/2 → 2/0, `usage_limits` 4/1 → 5/0 | (listed) | (listed) | Same registration route: the helpers opened `/workspaces` and filled a form that now lives at `/workspaces/new` |
| `redesign` | 7 / 1 | 7 / 1 (8 / 0 when re-run alone) | Backlog count read before the second card arrived (race, fixed by waiting for the card) |
| `engram`, `related_projects` | 14 / 0, 5 / 0 | unchanged | The `+` click stays on `/workspaces` |

Last full run: 231 passed, 1 failed (`redesign.tablero`, the race above). That module was then re-run alone and passed 8/8. A clean full re-run after that fix was not done.

Standalone smokes (`IWF_E2E_SCRIPTS`), one server, fresh database, last run:

| Script | Result | Note |
|---|---|---|
| `dock_smoke.cjs` | passes | The `Modelos` tab is now `Configuración` (`/settings`) |
| `tab_state_smoke.cjs` | passes | Registration form reopened with `+` after registering |
| `stale_dialog_smoke.cjs` | passes | |
| `terminal_keys_smoke.cjs` | passes | |
| `terminal_reconnect_smoke.cjs` | passes | |
| `touch_targets_smoke.cjs` | passes | Needs a running server (`SMOKE_BASE_URL`); it is not run by the runner's default suite |
| `git_changes_smoke.cjs` | intermittent | Passed in one run; failed in the last run at the first Cambios poll. `go/git_changes.e2e.cjs` passes in both full runs |
| `ui_smoke.cjs` | fails at "la pestaña Archivos se reconstruye al cambiar" | Earlier steps pass. Not resolved (see open items) |
| `background_jobs_smoke.cjs` | fails | Product gap (see open items) |

The Go module is what the full suite uses. The root modules that the Go suite does not replace (`agents_files`, `settings`,
`terminal`, `jira`) run in it and pass. The root copies of `workspaces`, `tasks`, `project_tree`, `related_projects` and
`code_hosting` are replaced by their `go/` copies in Go mode, so they only run without `IWF_E2E_TARGET=go`. Their
registration and route fixes were made, but they were not run.

Two notes on the measurements:

- `agent_settings.e2e.cjs` failed once, at the restore step of `update_agent_settings`, on the first
  full run after a server restart. It passed in three isolated re-runs and in the later full runs. The
  cause is not identified; it looks like a race in the bar's htmx swap. Re-run before reading it as a
  regression.
- `workspaces.list_workspaces` (empty-state) needs an empty database. Running the suite twice on the
  same database fails it, which is a precondition issue, not a regression. Use a fresh
  `IWF_DATABASE_URL` (the default `run_go.sh` run already uses a fresh one).

## Open items

Product (not fixed here; the tests describe the expected behaviour):

- Background jobs (`background_jobs_smoke.cjs` fails). The domain already counts them: the pi adapter adds the
  `gentle-jobs` status to the active subagents (`rpc_protocol.go`), and `StageAt` treats active subagents as working.
  The failure is in the test's timing: the fake agent's job lasts 6 s (`tests/fixtures/fake_agent.py`, outside the
  e2e surfaces), and the card link the smoke clicks only shows up once the job has ended, because the board list does
  not refresh after a create. Fixing it needs a longer fixture job (or passing `FAKE_AGENT_JOB_SECONDS` through the agent
  environment allow-list) and a list refresh on create.
- Task Archivos tab (`ui_smoke.cjs` fails at "la pestaña Archivos se reconstruye al cambiar"). The check looks for the
  same DOM node after a tab switch. Tab switches swap the whole task-tab region from the server (`tasks/<id>/tabs/<tab>`,
  `outerHTML`), so the Archivos pane is rebuilt by design. Keeping the node is a product decision, not a test fix.
- Git changes commit (`git_changes_smoke.cjs` fails after its steps pass). The browser logs htmx errors
  (`htmx:afterRequest`, `htmx:sendAbort`) during the commit, and the smoke fails on any console error. The base commit
  shows the same errors with this smoke, so it is pre-existing in the git panel.
- `engram.e2e.cjs` "tarea: Memorias" is flaky, also on pristine HEAD (1 failure in 3 runs there, none in 3 runs with the
  chat image modal id change). The test injects a memory stamped with whole seconds and the server splits branch
  memories from earlier ones with `models.SplitSince` (`!UpdatedAt.Before(task.StartedAt)`), so the failure points at
  timing around that split. The exact race has not been traced.
- Commit button: the Go button is never disabled; the message field is `required` (known difference, see the
  go-migration notes). An empty message is rejected by the browser; nothing is committed.
- Root modules shadowed in Go mode (`workspaces`, `tasks`, `project_tree`, `related_projects`, `code_hosting`) were not
  run: `run_go.sh` always sets `IWF_E2E_TARGET=go`, so their root copies cannot run against the Go server.

Test side:

- `end2end/go/move_home_smoke.sh`: passes (HTTP checks and the browser card, exit 0).
- `end2end/go/related_projects_real.sh`: uses the real `claude` binary and model usage. Run once: 1 of 2 scenarios passed.
  The second scenario timed out waiting for the task card link after the create (the same card-link gap as above).
- `end2end/go/chat_flicker_real.sh`: runs `chat_flicker.e2e.cjs` against the real `pi` binary (it spends model usage; the
  prompts ask for one word). `run_go.sh chat_flicker` runs the same scenarios with the fake agent. Both pass.
- `end2end/touch_targets_smoke.cjs`: passes against the Go server, including the Jira tap in the shell navigation.
- `end2end/agent_settings_runtime_test.cjs` (node unit test of the shared runtime helper): 5 of 5 pass, no server.
