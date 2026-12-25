# Bot app control: integrations, workspaces, tasks and knowledge
Branch `iwf/ajustes-bot-e1347183-9231-4e24-85ff-27ba543ce0fc`. State: planned 2026-12-24, waiting for the user's approval to implement.

## Specs
- S1 (mechanism): new tools go into the bot's in-process registry (`application.NewToolRegistry`). No MCP server and no new HTTP API ("Solo el bot"). Each new group is a toolset the user enables per bot. Tools work with every provider kind, including `claude-code`.
- S2 (existing): "crearse un scheduler propio en su bd de perfil o añadirse skills" is covered by `cronjob_manage` and `skill_manage`. A test proves a bot can use both, and a scheduled run sees the new toolsets.
- S3 (integrations): "genera algún endpoint que aglutine de forma genéricas estas integraciones conforme se añadan más, como plugins o adapters". One generic tool lists the configured integrations and their typed actions (name, read/write, argument schema) and runs one. Adding an integration means adding one adapter and registering it in the composition root; the tool does not change. The model never receives a token, in results or errors.
- S4 (actions v1, "Leer y colaborar"): GitHub and GitLab: list and read repos, issues and PRs/MRs; create issues and PRs/MRs; comment. Jira: list and read issues, create, comment, transition. No merge, no CI, no delete, no closing of PRs.
- S5 (workspaces and tasks): "Crear, consultar, iniciar y validar, pero no mergear". List and create workspaces; list, read (state, result, diff), create and start tasks. No tool merges, finishes, discards, deletes or edits them.
- S6 (validate, "Revisar y pedir cambios"): the bot reads a task's result and diff, gives a verdict and sends corrections to the task. It does not close or merge it.
- S7 (knowledge): add new RAG knowledge from text and notes, URLs, files and repo folders, and issues and PRs. It is stored in the bot's profile DB, chunked, searchable, with its source recorded; ingesting the same source again replaces it. The bot can list and remove its sources.
- S8 (approval, "Las que escriben"): reading is free; creating, modifying, starting or sending asks for approval in the existing permissions screen (once, always, deny).
- S9 (unattended, "Dejar pendiente y avisar"): in a scheduled run, an action that needs approval stays pending, the run goes on with the rest and the user is notified.
- S11 (MCP servers): "vamos a dejar añadir mcps desde la interfaz ... Para que el usuario pueda hacer crecer los bots. También skills". The user adds, edits and removes MCP servers per bot from the UI: remote HTTP URL or local command ("Remotos y locales"). A local command is shown and confirmed when added. Each server is one more integration behind the T2 port; its tools are writes (approval) unless the user marks them as read. Stored secrets are never shown to the model. Skills are already manageable from the UI.
- S12 (workspace access): "el acceso a ficheros como directorios extra que tú asignas al bot, y las acciones como permisos". In the bot settings the user assigns which workspaces the bot can see, read-only by default, write optional, also in scheduled runs. Actions (create workspaces, create or start tasks, send corrections) still ask for approval with or without the directory assigned. Without assignment, leaving the bot directory asks as today.
- S10 (out of scope): encrypting stored tokens is planned separately. External agents (task runtimes) get no access to these tools.

## Assumptions to confirm
- A1: writes to the bot's own profile (memory, skills, schedules, knowledge) keep today's behavior: no approval, recorded. S8 applies to what leaves the profile.
- A2: file and folder ingestion reads only inside the bot's assigned workspaces (S12) and its directory, and skips `.git`, `.env*` and key files.
- A3: a pending action is not replayed by the app; after "allow", the bot repeats it in its next run or message.

## Tasks
Each task: test-first, hexagonal slice, depguard clean (the bots module reaches other features only through its outbound ports, mapped in `internal/app/app.go`), one work-unit commit.

| ID | Specs | Task | Route | Risk | Commit |
| --- | --- | --- | --- | --- | --- |
| T1 | S8, S9 | Approval gate for tool actions: reuse the permission book, typed request kind, pending + notification in scheduled runs; screen labels; migration if the kind is constrained | worker | item 2 | 263f7b4a + follow-up |
| T2 | S3, S10 | Integration port and action catalog, the generic `integrations` tool, toolset, bot settings checkbox | inline | item 2 | 3a1b3b59 |
| T3 | S4 | GitHub and GitLab adapters (extend `code_hosting` clients where an action is missing) | worker | item 2 | |
| T4 | S4 | Jira adapter | worker | item 2 | |
| T5 | S5, S1 | `workspaces` and `tasks` tools: list, create, read, start | inline | item 2 (starting a task runs code) | |
| T6 | S6 | Read result and diff, send corrections to a task | inline | item 2 | |
| T7 | S7 | `knowledge` tool: ingest text and URLs (through the existing web guard), list, remove; migration for sources | inline | item 1 | |
| T8 | S7 | Ingest files, repo folders, issues and PRs (needs T3, T4 for the last) | inline | item 2 | |
| T9 | S5, S8 | Verify the bot cannot bypass the gate through `http_request`, `web` or `bash` against the app's own local address or database; close any gap | inline | item 2 | |
| T10 | S1, S2, all | Playwright e2e, claude-code protocol check, full regression, codegraph update | inline | none | |
| T11 | S11, S8 | MCP client adapter and per-bot server management screen (HTTP and local command), migration; runs before T10 | worker | items 1, 2 | |
| T12 | S12 | Assigned workspaces per bot: settings UI, migration, guard roots for read and optional write (file tools and bash sandbox); before T5 and T8 | worker | items 1, 2 | |
| T13 | all | Fix every fixable advisory finding listed under `## Findings backlog`; after T11, before T10 | worker | item 2 | |
| T14 | all | Bump the version (0.58.2, done early by user request; was 0.58.1) | inline | item 5 | |

T3 and T4 are independent and can run in parallel after T2.

## Findings backlog
Fix all that are fixable (T13); state why for any left out. Append new ones as they appear.
- Approval gate (T1): crash between claiming and saving a notice loses the notification; an audit failure spends an allow-once grant; audit errors dropped on pending/denied calls; "allow always" overrides an earlier exact deny; a racing deny may be pruned; failed notification write reads as "bot not found"; Permissions intro does not mention tool actions; missing tests for the screen row mapping and the real-store notice release; reordered JSON keys ask again (kept on purpose).
- Integrations (T2): invisible code points outside the covered categories are not escaped; detail scrub misses escaped secrets; large detail rendered on every poll; oversized call refused even with a grant, limit undocumented; `Secrets` error on an unconfigured integration reads "unavailable"; repeated key shows both values (reject); unchecked-integration cause.
- GitHub/GitLab (T3): filtered PRs make short pages with no has-more; list results unbounded per entry; page 0/per_page 0 silently defaulted; stale registration comment; GitLab resource cap 200 vs 128 bytes; token prefix can leak at the 300-rune error cut; allow-always scope has no host.
- Jira (T4): untested read_issue/list_transitions mapping; create_issue error does not say the issue may exist; useless parent-epic reads in search; text trimmed after approval; non-description fields scrubbed after JSON encoding; 307/error text reaches the model unwrapped.
- Workspaces (T12): settings handlers untested (editBot/updateBot); failed workspace read can clear assignments on resubmit; bot update and assignment are two writes; missing folder still listed; dropped assignment not logged; relative data folder refuses all; duplicate-entry rule untested; module wiring (guard Extra, grants wrapper) untested; tie rule untested; `real_path` CHECK assumes `/`; `credentials*` also matches source files; lookup failure affects only outside paths (confirm).
- Bot directory pin (453f538e): any bot update re-pins even if the directory did not change (re-pin only when it changes or the user confirms); a bot saved before its directory exists, under a linked parent, is refused until saved again; flaky `TestRunNowMarkSurvivesTheScheduledRun`.
- Tasks tools (T5): "allow always" on create-and-start lets any later prompt run agents (make agent-starting actions allow-once only, told to the user); workspace assignment not applied to task listing (document); summary can push "will run an agent" or the repo root out of view (put first, limit names); start error not escaped; adapters' create/register mapping untested; ResolveRoot hides git's error.
- Task review (T6, review-55abb079e8dc914a): with a cut patch, a file past the cut reads as "not changed" (say it was cut, use Stat); quoted non-ASCII diff paths show as protected; the app adapter (messages, diff, send) has no test; history read is unbounded; small race between start approval and the stored prompt.
- Task diff (T6): the bot sees tabs as \u0009 (breaks reading tab-indented code); unstaged `mv` of a protected file shows the untracked copy (protection is by name); node diff format has no tests; the two diffFormat copies can drift; long prompts (>16 KiB detail) cannot be started by a bot.
- Knowledge (T7): URL source records the requested address, not the final one after redirects; multi-line source names forge list lines; no test for the byte-cut notice; source labelling failure breaks all memory search; source limit checked after fetch and embeddings; embedding error cause dropped; undo of a removed source loses the web origin.
- Knowledge files (T8): a folder is one memory capped at 20,000 characters, so a real repo is mostly cut (store per file under the folder source; told the user); file count overstates what was kept; duplicate names during merge conflicts; deleted tracked files reported as links; one unreadable file aborts the folder; read loop ignores ctx and skipped files are unbounded; unreadable folders misreported; real provider locators (GitHub/GitLab/Jira) untested; issue recall quoting untested; issue/PR operation allowlist lives in application; a tracked folder replaced by a link to .git is ingested (check SecretPath on the resolved path); nested repositories' ignored files are included from a plain parent; every folder ingest is refused when the bot directory is inside a repository; one hard-linked file fails the whole folder.
- Gate bypass (T9): a bot directory that did not exist at save and is later linked into the data folder is not re-checked at use; sandboxed bash against the data folder has no dedicated probe; an approved unsandboxed command has the host network (by design); web_search operator endpoint could point at the app.

## Log
- L1 (user, 2026-12-24): "Quiero que el bot pueda controlar las funciones como por ejemplo crearse un scheduler propio en su bd de perfil o añadirse skills, información RAG nueva, … También tiene acceso a las credenciales de las integraciones, genera algún endpoint que aglutine de forma genéricas estas integraciones conforme se añadan más, como plugins o adapters, como acceso a GitHub o gitlab o jira y esas cosas, así el modelo lo tendrá fácil. Quiero que que puedan crear workspaces o tareas nuevas. No si si tenemos que crear apis MCP o se te ocurre otras opciones. Pregunta dudas para diseñar el plan odd"
- L2 (decisions): bot only; typed actions; approval for writes; knowledge sources: text, URLs, files and repos, issues and PRs.
- L3 (decisions): tasks "Crear, consultar, iniciar y validar, pero no mergear"; integrations read and collaborate; pending + notify when unattended; token encryption out of this plan.
- L4 (decision): validate means review and ask for changes.
- L5 (evidence, exploration): the bot already has a tool registry, per-bot SQLite with FTS and embeddings, scheduler, skills and permission screen; GitHub, GitLab and Jira clients are not exposed; no MCP; tokens are stored in plain text.
- L6 (T1, 2026-12-24): done in 263f7b4a. Native review review-b55b9f917492e046 approved, no blockers. Gate: `application.ToolGate.Run(ctx, outbound.ToolCall{BotID, Scope, Summary, Arguments}, action)`, wired as `di.Module.ToolGate`. Allow once binds the exact arguments; allow always binds the scope. Fixed after review: R3-001/R4-002 (message claimed a notification).
- L7 (T1 advisories left): R4-001 crash between claiming and saving a notice leaves the request only on the Permissions screen; R4-003 reordered JSON keys ask again (kept: fail closed, canonicalizing could merge different calls); R3-002/R3-003 missing tests for the screen row mapping and the real-store notice release.
- L8 (T1 verify, 2026-12-24): S8, S9, A3 met at gate level on 80056c26, no blockers. Open advisories: the screen shows summary and digest, not the arguments (T2-T5 build the summary from the executed arguments); audit errors dropped on pending/denied calls; an audit failure spends an allow-once grant; "allow always" overrides an earlier exact deny; permissions intro text does not mention tool actions; a failed notification write reads as "bot not found". Not verified: a real tool, a real scheduled run, the screen in a browser.
- L9 (user, 2026-12-24): "Puede ser chulo que unifiquemos las integraciones con una interfaz genérica vía MCP, no se si sería más sencillo". Recommendation: keep the in-app adapter port and add later an MCP client adapter (T11). Awaiting the user's answer; T3/T4 wait for it.
- L10 (user, 2026-12-24): "Ah vale pues seguimos con el plan como estaba". No MCP task; T3/T4 use own adapters after T2.
- L11 (user, 2026-12-24): "Pero si vamos a dejar añadir mcps desde la interfaz no? Para que el usuario pueda hacer crecer los bots. También skills. Es así no?" Decision: MCP servers, remote and local; T11 added. Supersedes L9/L10 only for user-added MCP servers: GitHub, GitLab and Jira keep their own adapters. S1's "No MCP server" still holds (the app is an MCP client only).
- L12 (T2, 2026-12-24): done. Adapter interface: `outbound.Integration`; registration point `internal/app/bots_integrations.go`; gate scope `integration:<id>.<action>:<resource>`. Every run marks the conversation as having read external content, writes included.
- L13 (user, 2026-12-24): "El acceso a los workspaces debe ser tratado como un permiso o como directorios extras que tiene acceso el bot?" then "Ok, si me gusta como dices". T12 added; A2 narrowed to assigned workspaces.
- L14 (2026-12-24): T3 9ad8d879, T4 e8c4c904, wiring 6eb16ffa, T2 hardening 5575c233. Reviews: T4 review-3cc141227506ab40 approved; hardening review-0d2968c4f97c6d54 approved; T3 review-83e4e913a66a8ff5 needs correction (GitLab quick actions, GitHub comment kind, merged PR state), in progress. Independent verification of T2/T4 running.
- L15 (2026-12-24): T3 review validation inconclusive; user chose an independent verifier and leaving review-83e4e913a66a8ff5 unfinished (it may block a push). Verification of d320910d: S8 met, S4 met after the get_issue fix. Open T3 advisories: GitLab resource cap 200 vs 128 bytes; a provider echoing the token across the 300-rune error cut leaks a prefix; allow-always scope has no host; GitHub comment bot commands are sent as approved. T2/T4 verification of 5575c233: S8 blocker (shown text differs from sent), being fixed.
- L16 (2026-12-24): T2 and T4 done. S8 blocker fixed (60b06b8e, review review-2913a48ed9a6fcfe approved; repeated key closed in 58424e7f) and re-verified at 58424e7f. Advisories left: Jira trims text after approval; the arguments block shows both values of a repeated key though only the last is sent; non-description Jira fields are scrubbed after JSON encoding.
- L17 (user, 2026-12-24): review found sandboxed bash could read protected files and change .git in assigned workspaces. Decision: "Sin bash en workspaces" — only the file tools reach them. Narrows S12.
- L18 (2026-12-24): verification of b9356c1a found the link-swap blocker; fixed by pinning the real path at assignment. Remaining: a microseconds window between resolving the root and opening it, which needs write access to the workspace's parent; OS sandboxes not run for this change.
- L19 (2026-12-24): verification of ad7994a8: S12 unmet only when an assigned workspace lies inside the bot directory (sandboxed bash writes it). The rest met through the composed app. Waiting for the user's choice.
- L20 (user, 2026-12-24): "si el directorio de trabajo del bot es a su vez un workspace el bot tiene todos los permisos sobre ese workspace" (first: "si está dentro de un workspace tiene todos los permisos"). Narrows S12: the bot directory always has full permissions (file tools and bash), whatever the assignment says. Parent's reading, stated to the user: this includes a workspace inside the bot directory.
- L21 (user, 2026-12-24): "Cuando termines corrige todos los hallazgos corregibles". T13 added.
- L22 (2026-12-24): verification of 3a7bfa1e: S12 unmet, a bot directory replaced by a link to a read-only workspace grants writes (a link to an unassigned folder did so before this change). Fix: pin the bot directory's real path, as L18.
- L23 (user, 2026-12-25): "Cuando termines sube versión a 0.58.1". T14 added.
- L24 (2026-12-25): T12 done. S12 verified at 453f538e with no blockers (c4bdeda2 review approved).
- L25 (2026-12-25): T5 committed da238611 + ba077013, review review-2aa2d206655dd054 approved. Told the user agent-starting actions will become allow-once only unless they object.
- L26 (2026-12-25): T5 done, verified at ba077013 with no blockers. Advisory fixed with T6: the start approval must show the prompt the agent will receive.
- L27 (2026-12-25): T6 committed 49bb2ed7, review approved; diffs use guard.SecretPath.
- L28 (2026-12-25): verification of 49bb2ed7: protected file contents leak through the diff with color.ui=always, diff.external or diff.renames=false. Fixing.
- L29 (2026-12-25): T6 done: leaks through git settings closed (cf7b7ff1, bb551cee, 64481701 and a rename fix), review review-015f0e8bb8cdc975 approved; review-3d7203020e479d41 stayed escalated (its finding is fixed).
- L30 (2026-12-25): T7 committed a85c4f75 + fix, review review-b38ed741f177c61d approved.
- L31 (2026-12-25): T7 done, verified at f0fb280b with no blockers. Gap fixed with T8: a bot with only `knowledge` cannot read its sources.
- L32 (user, 2026-12-25): "Sube versión a 0.58.2". Done now; supersedes L23.
- L33 (2026-12-25): T8 committed b5b78e52 + e5af230e, review review-9373aa5eb8e5f392 approved after closing a critical host-command execution through git configuration.
- L34 (user, 2026-12-25): "haz pull de master, hay conflictos". Merged 427b790c in 98ed7a24; version stays 0.58.2; core migrations renumbered to 2026122511..15.
- L35 (2026-12-25): T8 done: partial-clone lazy fetch closed in 05b96c28 (RED/GREEN).
- L36 (user, 2026-12-25): "Ok sigamos" after being told: agent-starting actions become allow-once only, and folder knowledge stores one memory per file, unless they object. Both go into T13.
- L37 (2026-12-25): T9 committed; `bash` no longer accepts `allow_network`; data folder denied to path actions even with approval.
