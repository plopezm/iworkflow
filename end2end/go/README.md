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
| Whole Go suite, in parallel shards (default: 3, fewer under load) | `end2end/go/run_go.sh` or `make e2e` |
| Whole Go suite, 2 shards | `IWF_E2E_SHARDS=2 end2end/go/run_go.sh` or `make e2e IWF_E2E_SHARDS=2` |
| Whole Go suite, one server (sequential) | `IWF_E2E_SHARDS=1 end2end/go/run_go.sh` |
| One area (name substring) | `end2end/go/run_go.sh workspaces` (or `make e2e FILTER=workspaces`) |
| The split over the shards, without running | `make e2e-plan` (`IWF_E2E_SHARDS=<n>`, `FILTER=<area>`) |
| Standalone smoke scripts, one server | `IWF_E2E_SCRIPTS="end2end/dock_smoke.cjs end2end/tab_state_smoke.cjs" end2end/go/run_go.sh` |
| Node unit steps first (no server needed) | `IWF_E2E_UNIT=1 end2end/go/run_go.sh ...` |
| Unit steps only, without a server | `node --test web/static/js/` |
| Terminal keys and touch scroll unit test (29 tests, no server) | `node --test end2end/terminal_keys_test.mjs` |

Area filters match the area name or file name. `workspaces` runs the area `go/workspaces.e2e.cjs` only.

In Go mode the runner runs the area files `end2end/go/<area>.e2e.cjs` (see Areas). Every module of the suite is in an area,
root modules without a Go copy included. A root file listed in an area's `replaces` is skipped: it is the Rust-era copy of a
module the area replaces.

## Parallel shards

The suite runs in shards, in parallel, from one command. Each shard is a child run of `run_go.sh` with its own
server, database, `HOME`, worktrees, mocks (Jira, GitLab, usage, fake model, fake MCP, fake Engram), ports, run
directory and scratch directory. The parent builds `iworkflow` and `irelay` once and the shards run those binaries.

- `IWF_E2E_SHARDS=<n>` sets the number of shards. Unset, the count follows the load when the run starts (`shards.cjs default-shards`):
  3 while the 1-minute load is under half the cores, 2 under the cores, 1 at or above them (fewer shards keep the CPU for each
  one). The choice is printed on stderr. `IWF_E2E_SHARDS=1` runs the whole suite in one
  server, as the suite ran before the shards. A shard with no module is not started, so a filter that matches fewer
  modules than shards starts fewer shards.
- `IWF_E2E_SCRIPTS` (standalone smokes) always runs in one server, whatever `IWF_E2E_SHARDS` says. The runner prints a
  note when the shard count is not used.
- Module filters (`run_go.sh <name>`, `make e2e FILTER=<name>`) select the modules first and the selected modules are
  split over the shards.
- Ctrl-C, TERM or HUP to the parent stops every shard: each shard closes its browser, stops its server and mocks and
  removes its scratch directory. The parent waits 30 s for them and then kills the process groups. The run exits 130 (INT),
  143 (TERM) or 129 (HUP). A stop before any shard started (an interrupt during the build) returns at once.

### How the modules are split

`end2end/go/shards.cjs plan <n> [filter...]` prints the split; the runner calls it with the same arguments:

- Each area has a weight: its recorded duration in `end2end/go/shard_timings.json` (milliseconds, the sum of its tests).
  An area without a recorded duration is estimated from its test count times the average cost of the recorded tests.
- An area is one unit and always runs in one shard. The modules that share state that outlives one suite are in one area: the
  Jira mock keeps its issues and links until a suite resets it (`/_reset`), and the launchers of "Abrir con" are global to the
  server. `SAME_SHARD` (in `shards.cjs`) joins areas into one unit; it is empty now. A new module that shares such state goes in
  the same area.
- The units go to the lightest shard, longest first (ties to the lower shard). The same modules, timings and shard
  count always give the same split.
- Each shard runs its areas in the run order of the suite: `workspaces` first, then the others by name. A shard that
  holds `workspaces` runs it first on its empty database.
- Every shard has its own database. A module that reads data another module leaves behind must be in the same area, or set
  that data up itself.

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
no results, or a test fails. No test is retried. A run directory that an earlier run used loses its `shard-*` directories
before the shards start, so the merge reads only this run's results.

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

### Measured (T3)

The suite as 23 areas (744 tests, same tests as before the grouping). Times are wall clock on a machine that other sessions
also used, so they are not a clean comparison with T2.

| Run | Slowest shard | Result | Notes |
|---|---|---|---|
| `make e2e` (3 shards, default), full suite | 1873 s | 743/744 | One failure, `terminal.Terminal: a notice of a claude task is a toast on every open page and dismisses itself` (toast not seen in 25 s). Shard wall times 1697 s, 1851 s, 1873 s. |
| Affected areas, 3 shards (`workspaces workspace_organize bots_chat bots_login_tools terminal integrations`) | 567 s | 181/184 | Three failures, below. Run before the last fixes to the runner (report order) and the timings. |
| `integrations` and `terminal`, 2 shards (the report-order check) | 207 s | 72/73 | `tarea: "Memorias"...` in `engram` failed once (below). Shard order: `terminal` was reported before `integrations` ended. |
| `integrations` and `terminal`, one server | n/a | 73/73 | The same areas run alone: the affected-run failures did not repeat. |
| `terminal`, one server | n/a | 20/20 | The toast test passes alone (13.9 s). |

The areas were balanced from the durations of HEAD (estimated shards: 1549 s, 1568 s, 1578 s); after the full run the
measured durations are recorded in `shard_timings.json` (`shards.cjs record`).

Failures of the parallel runs, all timing waits in their own test, none reproduced when its area ran alone:

- `fase del MR` tests in `integrations` and the `mr panel reload` and `mr panel pause` tests (from the root copy, `mrPanelTests`),
  `finish_task: loading al buscar procesos, lista con el proceso y panel de progreso al cerrarlo` (`terminal`), and
  `tarea: "Memorias" está a la derecha de "Ver diff"...` (`integrations`, `engram`): each failed once in a parallel run and passed
  when its area ran alone. The `mr panel` tests and `finish_task` also passed at HEAD when run alone (19/19 with `code_hosting`
  and `finish_processes`). The cause under parallel load is not established.
- `Terminal: a notice of a claude task is a toast...` (above): failed once in the full run, passed alone.

### Measured (T7)

The four load-sensitive tests of T3 (L9). Each cause was reproduced first: with a delay injected on the path of the test, or
under parallel shards with 16 to 24 busy processes on the 12-core machine. Each fix was checked under the same condition.

| Test | Cause (evidence) | Fix |
|---|---|---|
| `Terminal: a notice of a claude task is a toast…` | The agent started at "Iniciar ahora", and its notice comes 3 s after the launch (`tests/fixtures/fake_claude.py`). The hub keeps no toast for a page that is not subscribed (`internal/core/notify/hub.go`), and the task page subscribed after the navigation. With a 6 s delay before the navigation the toast never showed (25 s timeout, 1/1). | The task is created without starting; its page opens, its `/api/tasks/events` stream answers, and then "Iniciar" starts the agent. The same 6 s delay passes. |
| `finish_task: loading … panel de progreso` | The test held the preview GET and the finish POST for a fixed 2.5 s and 3.5 s, and checked the opacity 500 ms later. Under load the check ran after the held request had ended: the element left `htmx-request` at about 2.7 s and its opacity went to 0 (probe samples in the shard log). | The holds are released by the test after its checks; the opacity check waits for opacity 1. |
| `mr panel reload`, `mr panel pause` | The title was typed into a card that the tab content replaced a moment later: the finish refreshes the tabs (`tabs/code-host`, then the body), and the typed marker was lost. The create then used the default title, the phase was "Lista para mezclar" and `ci_running`/`mr-poll` never came (server log and DOM dump under load). A clock pause that came too early was ruled out: a 2.5 s delay between the pause and the click passed 3/3. | `openMrTab` waits for the tab content request, the body request after it, and a new card with no swap in flight. |
| `tarea: "Memorias"…` (engram) | Not reproduced: the engram module passed under 24 busy processes, the integrations area under 16, and both full runs. Cause not established; no change. | none |

Runs after the fixes:

- Affected areas (`terminal integrations`, 2 shards, 20 busy processes), twice: 73/73 each time.
- `make e2e` (3 shards, default), run 1: 2676 s wall, 735/744, exit 2 (`make` recipe error). Failures verbatim in the run log:
  `agent_modes` codex x3 (`waitFor` 25 s), `board` resúmenes delete (`waitForResponse` 30 s), `chat` btw pi follow-up (20 s),
  `integrations` franja de sincronización push fallido (25 s), `jira` merge links the issue (15 s), `project_tree_files` list (12 s),
  `dock_layout` split (click 30 s). The four targeted tests passed. Load average during the run was 30 to 56 (other sessions).
- `make e2e` (3 shards, default), run 2: 1795 s wall, 743/744, exit 2. Failure: `board.start_task` "Iniciar en la tarjeta muestra el
  spinner de carga mientras arranca" (`waitForResponse` 15 s). Load average 3 to 25. The four targeted tests passed.
- The other failures (nine in run 1, one in run 2) are not root-caused and not fixed here. Their waits are 12 to 30 s, and run 1
  had the higher load. Whether the shard count should depend on the load is open.

### Open

- `resúmenes: al generar con el agente activado se ejecuta el agente, el modelo y el esfuerzo elegidos` (T3): the test has one
  wait budget for the agent (`AGENT_WAIT_MS`, 150 s, under the 180 s per-test limit), so a missing agent line fails with its own
  message instead of the runner's time limit. It passed alone in 15 s in the T3 check. The three-minute agent run of the earlier
  full runs was not seen again in T3; under load it is still the one to watch.

### Known limits of the split

- The shards share the screenshot folders that some suites write under `/tmp` (for example `/tmp/iwf-e2e-screenshots`):
  they only write there, and no suite reads them back, so two shards writing the same file name at once is not a failure.
- The ports come from `free_port`, which binds and releases a port. Two shards can pick the same one in principle; the
  server of the second one then fails to start and its shard reports it.

### Measured (T8)

The wait floor, the load-aware shard count and the probes, checked under load: 20 busy processes (bash loops, stopped after
the runs) on the 12-core machine, 1-minute load 20 to 22 during the runs. Each run is the 7 areas of the nine tests with
`IWF_E2E_TEST_MATCH` (19 tests: the 10 codex tests of `agent_modes` and the 8 other named tests), 3 shards.

| Run | Floor | Result | Failed |
|---|---|---|---|
| 1 | 60 s | 17/19 | `btw pi` follow-up (`eco:` text not shown, 60 s); dock split (60 s) |
| 2 | 60 s | 18/19 | dock split (60 s) |
| control | 0 (off) | 17/19 | codex chat "streams its answer" (`eco:` text, 25 s); dock split |
| diagnostic, one test | 60 s | 1 of 2 | dock split (failed, then passed with the diagnostic in place) |

- The floor works: the waits of these runs show `Timeout 60000ms exceeded` where the tests asked for 10 to 30 s; the control with
  the floor off fails at the test's own 25 s. A positive wait asking 300 ms passes when its element comes at 1.5 s; the same call
  marked `probe` fails at 0.4 s (`end2end/wait_floor_test.cjs`, 1.8 s against 0.4 s).
- The nine tests: the codex tests passed in both floor-on runs (10/10); `resúmenes: eliminar`, the three `franja de sincronización`
  tests, `mezclar enlaza el MR` and `list_project_directory` passed in every run. The merge test passed after its fixed poll
  became a deadline (21 s). `btw pi` failed once in two floor-on runs; `dock: partir un grupo` failed in 4 of the 5 runs
  that included it (the diagnostic run passed once). **Both are open**: not slowness (they fail at the full limit with the
  floor on and off), not root-caused here.
- Open, lead for the next step: `btw pi` (floor-on failure) and the codex chat test (control failure) both wait for the first
  answer (`eco: <prompt>`) of a task started at creation, on a page opened after it. If that answer is emitted before the page
  subscribes to the task's events, the page never shows it: the same shape as the T7 toast race, where the fix was to start the
  agent after the page subscribed. Not verified here (the server log does not record the page subscription).
- Open, dock split: the "Dividir a la derecha" item of the composer group is visible after the trigger click, then is not
  visible (or is covered by the group's body) and the menu is closed. Only the diagnostic run that passed was observed: a
  mutation observer on `#dock` counted no change in the 1.5 s after the click. The failing runs were not observed the same
  way. Not root-caused.

## Areas

The suite runs as 23 area files, `end2end/go/<area>.e2e.cjs`, one per area. Each area file lists the modules of the
area in run order, and each module is a file in `end2end/go/areas/<area>/`. The modules are the test files the suite had
before the grouping (T3), moved without changes to their tests. Names are unchanged, except a test whose name repeats inside its
area: it carries its module name as a prefix (`[module] name`; 14 tests now: 12 in `jira`, 2 in `tasks_core`). The runner
reports the area as the module.

The suite has 146 modules and 744 tests. The grouping kept every (module, test) pair: the
discovered tests were compared with the list before the move (the area of each module, and the name with its prefix).

Filters select areas, not modules: `run_go.sh integrations` runs the seven modules of the `integrations` area. A "run it alone"
line of the sections below that names a module runs the area that holds it (this table); a module cannot be run alone by its name.
A filter that matches no module exits nonzero (`No test module matches the filter ...`), in one server and in the shards alike.

An area file gets its tests from its parts through `areaTests` (`end2end/go/area_tests.cjs`). Every part must export a non-empty
`tests` array. A part that is a deliberate empty stub declares `emptyStub: '<reason>'` (the `settings` part of `workspace_organize`
is one). Any other part without tests fails the area when it runs, so a misspelled export cannot make an area look empty.

| Area | Tests | Modules (tests) | Note |
|---|---|---|---|
| `workspaces` | 25 | `workspaces` (9), `workspaces_refresh` (3), `workspace_register_load` (4), `workspace_path_edit` (5), `workspace_colors` (1), `data_home` (3) | first in the run: its empty-state test needs the fresh database |
| `workspace_organize` | 23 | `workspace_groups` (1), `workspace_create_flow` (7), `workspace_base_branch_remote` (3), `multi_project_tasks` (6), `related_projects` (6), `settings` (0) | workspace groups, creation, base branches, related projects |
| `jira` | 63 | `jira` (18), `jira_epics` (12), `jira_lanes` (6), `jira_task_tab` (12), `merge_jira_link` (3), `multiproject` (4), `project_picker_flows` (4), `settings_groups` (4) | one area: the Jira mock keeps its issues and links between its modules |
| `integrations` | 53 | `code_hosting` (18), `relay_nodes` (6), `transcription` (2), `cloud_accounts` (4), `engram` (14), `engram_settings` (4), `usage_limits` (5) | code hosting (GitLab), relay nodes, transcription, accounts, Engram, usage bar |
| `diff_git` | 27 | `diff_mobile` (1), `diff_project_loading` (1), `diff_projects_header` (6), `diff_report` (2), `diff_resize` (1), `git_changes` (1), `branch_manager` (6), `branch_search` (3), `branch_remote_loading` (3), `branch_loading_failure` (3) |  |
| `project_tree_files` | 23 | `project_tree` (10), `content_search` (4), `markdown_view` (4), `code_editor` (5) |  |
| `code_nav` | 22 | `code_navigation` (9), `code_navigation_diff` (7), `code_navigation_followups` (1), `code_navigation_mobile` (5) |  |
| `terminal` | 20 | `terminal` (6), `terminal_notice_toast` (1), `terminal_scroll` (6), `terminal_shell` (6), `finish_processes` (1) | terminal of a task, notices and process end |
| `dock_layout` | 33 | `dock_dirty_fields` (3), `dock_links_narrow` (1), `dock_open_file_morph` (2), `language_dock_panes` (2), `language_dirty_fields` (1), `language_morph` (1), `menu_overlay` (2), `panel_resize` (2), `stale_dialog` (4), `confirm_dialog` (5), `appearance_card` (2), `preferences` (7), `composer_halo` (1) |  |
| `tasks_core` | 28 | `tasks` (19), `tasks_edit` (9) | task list and task edit |
| `tasks_create` | 16 | `task_creation_projects` (4), `task_form_paste` (3), `task_header_workspace` (1), `task_composer` (5), `submit_progress` (3) |  |
| `task_panes` | 41 | `task_hooks` (9), `task_hooks_strip` (4), `task_leave_actions` (2), `task_tabs_state` (2), `task_attachments_lightbox` (2), `task_file_attachments` (2), `task_file_search` (20) |  |
| `bots_core` | 65 | `bots` (7), `bots_ui` (7), `bots_two_forms` (1), `bots_tab_state` (8), `bots_bot_screens` (12), `bots_cancel_confirms` (4), `bots_menu_flows` (4), `bots_changes` (17), `bots_s15` (5) |  |
| `bots_chat` | 47 | `bots_chat` (22), `bots_chat_back` (1), `bots_history_pending` (2), `bots_app_control_chat` (4), `bots_model_pickers` (4), `bots_model_preload` (2), `bots_model_retry` (1), `bots_form_pickers_screens` (5), `bots_folder_picker` (3), `bots_knowledge_sources` (3) |  |
| `bots_morph_refresh` | 18 | `bots_morph` (3), `bots_exceptions_morph` (1), `bots_permissions_morph` (2), `bots_refresh_morph` (6), `bots_schedules_morph` (6) |  |
| `bots_schedules` | 12 | `bots_schedules` (10), `bots_schedule_skills` (2) |  |
| `bots_settings` | 40 | `bots_settings_screens` (21), `bots_app_control_settings` (2), `bots_permissions` (17) |  |
| `bots_login_tools` | 16 | `bots_claude_login` (5), `bots_codex_login` (4), `bots_app_control_mcp` (7) |  |
| `agent_modes` | 51 | `agent_mode_prompt` (2), `agent_view_mode` (4), `agent_model_catalog` (5), `default_agent_mode` (3), `agent_settings` (7), `agent_settings_session` (1), `agent_prompt` (2), `agent_font` (1), `agent_terminal_prompts` (5), `agent_codex_chat` (7), `agent_codex_terminal` (4), `task_view_mode` (1), `agents_files` (9) | agent prompts, modes, model catalog, settings and the agent files |
| `board` | 40 | `board_attention_card` (1), `board_live_sidebar` (1), `board_refresh` (4), `board_tabs` (1), `dashboard_graph_refresh` (3), `dashboard_tabs` (2), `summaries` (7), `redesign` (8), `logs` (4), `tasks_board` (5), `tasks_graph` (4) | board, dashboards, summaries and the board's task tabs |
| `chat` | 34 | `chat_flicker` (2), `chat_links` (6), `chat_time` (1), `btw_pi` (4), `btw_questions` (11), `btw_thread` (10) | chat flicker and links, the date note and the btw thread |
| `task_actions` | 32 | `tasks_actions` (10), `open_with` (8), `open_with_projects` (3), `task_actions_layout` (4), `modals_mobile` (7) | one area: the "Abrir con" launchers are global to the server |
| `task_lifecycle` | 15 | `task_multi_lifecycle` (11), `task_subagents` (4) |  |

The areas are the units of the shard plan: a module is never split over two shards, and an area is never split either. Module
files the suite no longer runs as modules stay where they were:

- `end2end/<module>.e2e.cjs` of `code_hosting`, `project_tree`, `related_projects`, `settings`, `tasks` and `workspaces` are the
  Rust-era copies that the Go copy in an area replaces. Their areas list them in `replaces` (`end2end/modules.cjs`), so the runner
  skips them in Go mode. They are removed with the other duplicates (T4).

Standalone smokes stay as they are (S5): `end2end/*_smoke.cjs` and `end2end/terminal_resize_test.mjs` are top-level scripts that
run on import and exit, with no `tests` list, so joining an area would rewrite them rather than move them. Five run through
`make e2e-smoke` (`dock_smoke`, `tab_state_smoke`, `diff_tab_state_smoke`, `ui_smoke`, `dock_loading_smoke`); `terminal_keys_smoke`,
`terminal_reconnect_smoke` and `touch_targets_smoke` run with `IWF_E2E_SCRIPTS`; `terminal_resize_test.mjs` runs with `node`.

## Time limits and timing report

Each test has a time limit (`IWF_E2E_TEST_TIMEOUT_MS`, default 300000 ms, at least 180 s). A test over its limit fails on its own:
its context is closed and the run goes on. No test is retried. The runner ends with a timing report: the wall time, the slowest
tests and the slowest modules (the sum of their tests).

### Load: one wait floor (T8)

A positive wait (`waitFor`, `waitForFunction`, `waitForResponse`/`Request`/`URL`/`Event`, click and fill actionability, a polling
helper) fails when its time runs out, and under load it runs out while the element or the response is still on its way. So the
suite has one floor for them, `IWF_E2E_WAIT_MS` (default 60000 ms, `end2end/wait_budget.cjs`):

- `harness.cjs` raises the `timeout` of every positive call of the page, its locators and its context to the floor when the
  call asks for less (`installWaitFloor`). A call with no timeout uses the page default, which is the floor too. A test does not
  change: its short `timeout: 5000` is a floor of 60 s under load, and costs nothing when the element comes in time.
- A polling helper takes `budget(ms)` for its deadline: the larger of `ms` and the floor (a deadline measured in rounds is not one:
  the rounds take longer under load).
- The per-test limit is 5 times the floor (at least 180 s), so a test with its steps at the floor still has room.
- `IWF_E2E_WAIT_MS=0` turns the floor off (the calls keep their own timeouts; the page default stays 30 s).

A negative probe keeps its short timeout: a wait whose timeout is the normal outcome (an element that may be absent, an optional
control, a retry round, a settle that may never come). It says so with `probe: true` in its options, and the marker is removed
before Playwright sees the call. A wait that catches its timeout only to let the next assertion report the failure is not a
probe: it is a positive wait, raised like the others. The probes are the calls with `probe: true`; `grep -rn 'probe: true'
end2end` lists them.

`end2end/wait_floor_test.cjs` checks the floor against a page that shows an element after 1.5 s: a positive wait asking 300 ms
passes, the same call marked `probe` fails at 0.4 s, and a positive wait that never succeeds runs to the floor. Run it with
`node --test end2end/wait_floor_test.cjs` (no server).

`IWF_E2E_TEST_MATCH=<regex>` runs only the tests whose `module.test` name matches, in the selected areas: the verification of
a group of tests (for example `IWF_E2E_TEST_MATCH='^board\.resúmenes' end2end/go/run_go.sh board`).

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
