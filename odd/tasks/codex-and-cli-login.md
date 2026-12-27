# Subscription login through the official CLIs, and Codex as bot provider and agent

Subscription providers sign in with OAuth in the user's browser through `claude auth login` / `codex login`.
iworkflow never reads, stores or sends a subscription token. Codex gets full parity with Claude and pi, in phases.

## Specs

- S1 User: "Quiero que si el proveedor es de sub, se haga solo, es decir, loguear al usuario usando su navegador usando oauth y no usando un "Token de navegador". Lo mismo para openai". Method chosen: official CLIs.
- S2 Saving a subscription bot provider (`claude-code`, later `codex`) with no active session starts the CLI login by itself (`claude auth login --claudeai`, `codex login`). The provider row shows the session state (connected, not connected, signing in, failed, CLI not installed) and offers to sign in again when not connected. A logged in CLI starts nothing.
- S3 The browser opens on the machine that runs iworkflow. While a login is pending the screen also shows the authorization URL the CLI printed and, if the CLI accepts a pasted code on stdin, a field to send it. The pending login can be cancelled.
- S4 At most one login per CLI at a time; it has a timeout; its process is owned and ends on cancel, timeout or app shutdown. URLs, codes and account emails are never logged or stored. The state refreshes by itself with morph swaps (AGENTS.md 3.5).
- S5 No credential field is offered for a subscription kind. The `token` credential of OpenAI-compatible providers and the retired Anthropic token keep their behaviour.
- S6 User: "Podemos añadir códex a proveedor de agentes, así todo de implementa junto de forma homogénea". Chosen: "Paridad completa por fases" (terminal, chat, status hooks, btw).
- S7 Bot provider kind `codex`: chat only, no secret and no base URL, runs the `codex` CLI non-interactively with its tools, MCP servers and user config disabled, same limits as `claude-code` (timeout, concurrency, scrubbed environment).
- S8 Agent runtime `codex`, terminal mode: selectable wherever the other agents are, launched in the task terminal (also on relay nodes), with model and effort selection from what the CLI really offers.
- S9 Agent runtime `codex`, chat mode: conversation through `codex app-server` (send, stream, stop, resume, approvals).
- S10 Agent runtime `codex`: task status hooks and btw, matching what `claude` offers.
- S11 The agent settings screen shows the session state and the same login control for `claude` and `codex`.

## Tasks

- [x] T1 Claude login: shared CLI login, bot provider screen auto-login (S1-S5) — worker — commit: this commit (`feat(bots): sign in claude-code providers through the claude CLI`)
- [x] T2 Codex bot provider and its login (S2-S5, S7) — worker — commit: d20aeb1a..b70ee3b5
- [ ] T3 Codex agent, terminal mode, relay, catalog, login control in agent settings (S8, S11) — worker — commit:
- [ ] T4 Codex agent chat (S9) — worker — commit:
- [ ] T5 Codex status hooks and btw (S10) — worker — commit:

## Log

- L1 User request: "Quiero que si el proveedor es de sub, se haga solo, es decir, loguear al usuario usando su navegador usando oauth y no usando un "Token de navegador". Lo mismo para openai"
- L2 No "browser token" exists in the code; taken to mean the "Subscription token" option and token-based subscription access. Chosen: official CLIs (not an own OAuth).
- L3 User: "Podemos añadir códex a proveedor de agentes, así todo de implementa junto de forma homogénea". Chosen: full parity by phases; Codex CLI may be installed in a temporary folder.
- L4 T1 done: `internal/core/clilogin` runs a CLI login (one per CLI, timeout, cancel, Close) and a status probe; the bots module signs claude-code providers in through it (save starts the login when no session exists; the row shows the session state, the link, the code field when the CLI asks, and cancel). The stand-in `tests/fixtures/fake_claude_login.sh` backs the Go tests and `end2end/go/bots_claude_login.e2e.cjs`. Real CLI behaviour observed in an isolated HOME: `auth status` prints JSON and exits 1 when signed out; `auth login --claudeai` prints the link, then `Paste code here if prompted >`. Covered: S1-S5. Not covered yet: the codex kind (T2).
- L4 T1 native review review-a8fd6523107c91c7 approved after correcting R3-001 and R3-002/R4-001. Non-blocking follow-ups, to fix in T2: truncated authorization URL when output splits (R3-005/R4-005); 2 s poll aborting a slow status probe (R4-002); unreadable status starting a login on save (R4-003); cancel answering "signing in" (R3-003). Left open: sequential probes per provider (R3-004/R4-004), hidden fields on kind switch (R3-006).
- L5 Codex CLI 0.180.0 (isolated copy in /tmp/codex-cli.G1pYfp/node_modules/.bin/codex, use CODEX_HOME under mktemp): `codex login` prints "Starting local login server on http://localhost:1455." and an https://auth.openai.com URL (also `--device-auth`); `codex login status` prints "Not logged in", exit 1; `codex exec` reads the prompt from stdin, has --json, -o, -m, --effort, -s read-only, --ephemeral, --ignore-user-config, --ignore-rules, --skip-git-repo-check, --web-search disabled, --disable <feature> (see `codex features list`); `codex debug models` prints JSON with supported_reasoning_levels; `codex app-server generate-json-schema --out DIR` gives the protocol.
- L6 T2 done: codex bot provider kind with the migration `20261227100000_add_codex_provider` (rebuilds `bot_providers` only), `codex exec` chat adapter (read-only, ephemeral, empty folder, no API keys, `--disable` tool features from `codex features list` 0.180.0), and `codex login` / `codex login status` (text answer: `Logged in using ...` / `Not logged in`; no pasted code). Covered: S2-S5, S7. The four T1 follow-ups are fixed with RED tests (`d20aeb1a`). Found: with foreign keys on, a rebuild that drops `bot_providers` fails (RESTRICT) when bots reference it, or cascades into the bot children; `db.Migrate` now runs migrations with the keys off and checks that the run breaks no reference (`77dc48a6`). The session poll uses `hx-sync="this:replace"` (AGENTS.md 3.5) with a trigger filter, `iwfSessionPollAllowed`, that does not fire while a request of the fragment is in flight, so a slow status probe is not aborted (`19f2073c`). Not verified: no model call, so the codex tool switches are unproven in effect; skills under CODEX_HOME and the CLI's built-in instructions are not switched off; codex reports no usage here. The templ generator version here differs from the committed one: regenerating a single file keeps the diff exact, but `make generate` would rewrite unrelated `*_templ.go`.
- L7 T2 native review: review-ef933625230b824c escalated (codex login status writes to stderr, verified with the real CLI and fixed); review-69086b6d07794850 approved after moving the FK guard into the codex migration. Follow-ups: codex failures other than a missing login only report the exit status (rate limit, quota, unknown model look alike); codex tool-call path untested; `--no-read-memories` and `--no-subagents` do appear in `codex exec --help`.
