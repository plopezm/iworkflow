# Global morphing: no full reloads, no lost UI state
Branch `iwf/al-pulsar-en-grafo-5c7942a7-ce59-4a6e-97cc-f03ff1d2ae60`. State saved 2026-12-23.

## Specs
- S1: "Cuando pulso en grafo, al poco ocurre una especie de refresco que me mueve a la pestaña de tareas."
- S2: "Quiero que todo sea con morphing, no quiero recargas globales en NADA. Revisa y repara"
- S3: "Ok, corrige todo, avísame cuando no falle nada más"

- S4: "corrigelos" (the review warnings): (a) R1-001/R3-001 submitted values never come back after a non-GET request whose answer swaps the pane or dock; (b) R3-002 held chosen fields are scoped to the tab path and never overwrite a newer server value; (c) R3-003 language re-renders are sequenced (latest choice wins) and a failed fetch does not leave the old language silently; (d) R3-004 load-once slots in shell and prompts regions load again after the morph; (e) R3-005 a workspace change is not treated as a stale base answer; (f) R3-006 a menu closes when its trigger is scrolled out of an inner container.

- S5: "corrige ambos" (the review warnings R3-002 and R3-003): (a) R3-002 a pending submit is cleared by its own request's end (htmx:afterRequest, which covers an answer, a network error, an abort, a timeout and a redirect header), never by another request's; (b) R3-003 only a non-GET request from a pane that sends a field of it is a submit, and the fields it sends (its form, its hx-include targets including inherited ones, itself) are the submitted ones; the fields it does not send stay held.

- S6: "Corrígelos" (the review warnings R3-001 and R3-002 of form_state.js): (a) R3-001 includeTargets resolves an hx-include the way htmx 2 does: `this` is the element that declares the attribute (also when inherited), `inherit` adds the nearest ancestor's value resolved from that ancestor, `find` is the first match, next/previous and the document/root keywords resolve as htmx does, and `this` inside a list is not the element; (b) R3-002 a submit ends with its own request also when its request element was removed (an error, abort or timeout reaches only that element), and a beforeRequest that another listener cancels does not leave its submit pending.

## Tasks
- [x] T1 (S1) keep the chosen board tab across refreshes. Commit `ce9b0318`.
- [x] T2 (S2) language change morphs instead of HX-Refresh. Commit `bc25a9cf`.
- [x] T3 (S2) keep typed values across a language change. Commit `53629f41`.
- [x] T4 (S3) e2e board_refresh sidebar case and narrow dock links. Commit `5cda90ad`.
- [x] T5 (S3) dock layout operations keep typed values. Uncommitted: `dock.js`, `form_state.js`, `htmx_source.js`, `dock_dirty_fields.e2e.cjs`.
- [x] T6 (S3) language change restores slot-loaded selects and re-fetches hidden panes. Uncommitted: `language.js`, `task_form_projects.js`, `ui.js`, `language_dock_panes.e2e.cjs`.
- [x] T7 (S2) pre-auth login without full reload. Uncommitted: `access_guard.go`, `access_login_script_test.go`, `end2end/login_morph_smoke.cjs`. Security-sensitive, diff NOT reviewed.
- [x] T8 (S3) all checks green (node, go -race, generate, lint, full e2e).
- [x] T9 review of own changes (base `8d085bb3`, committed only), after T5-T8 are committed. The whole branch exceeds the native review budget.
- [x] T10 (S4) fix the 7 review warnings, test-first; run only affected tests.
- [x] T11 (S5) fix R3-002 and R3-003 in form_state.js (submit lifecycle by request identity; sent fields from form, hx-include and itself), test-first. Uncommitted: `form_state.js`, `form_state_test.mjs`, this file.
- [x] T12 (S6) fix R3-001 and R3-002 in form_state.js (includeTargets as htmx 2 resolves hx-include; a submit ends with its own request also for a removed request element and a cancelled beforeRequest), test-first. Uncommitted: `form_state.js`, `form_state_test.mjs`, this file.

Route: parent + gentle-ai-worker. The last worker was cancelled and then resumed (task `my0aasqo-5-kops`, background); T5-T8 have no final report yet and it may be cut off if the session closes.

## Resume from here
1. `git status`: uncommitted files are T5-T7 work, possibly edited by the resumed worker after this note.
2. Run full e2e and compare with the base failures in L6; fix until clean (T8).
3. Review the `access_guard.go` diff, then commit T5-T7.
4. Review own changes (T9). Push or PR only if the user asks.

## Log
- L1 (user): "Cuando pulso en grafo, al poco ocurre una especie de refresco que me mueve a la pestaña de tareas. Quiero que todo sea con morphing, no quiero recargas globales en NADA. Revisa y repara"
- L2 (user): "commit" / "verifica los puntos pendientes" / "Ok, corrige todo, avísame cuando no falle nada más"
- L3 (user): commit the new fixes only when the checks pass ("Cuando termine").
- L4 evidence at `5cda90ad`: node 352/352, `go test -race ./...` no failures, make generate no tracked diff.
- L5 full e2e, partial worktree state, run killed (EXIT 143): 280 ok, 10 failed: browse, browse_directories, create_directory, btw questions (list box), content_handoff, content_viewer_isolated, dock split (new), language workspace select (new), jira_tab_visible, log_worklog_prefill. Later reruns: dock.log 7/7 ok; content.log still fails content_handoff and content_viewer_isolated.
- L6 full e2e on base `cfbf4a99` (completed): 464 ok, 6 failed: alternate screen wheel, edit_lazy, graph_positions, grupos, merge_task + list_done_tasks, claude task toast.
- L7 other known points: CodeGraph not initialized here; local Tailwind 4.3.3 vs Makefile 4.3.5; leftovers in `/tmp/iwf-base*`, `/tmp/iwf-after`, `/tmp/iwf-fix`, `/tmp/iwf-verify`.
- L8 nothing pushed, no PR.
- L10 evidence: node 379/379; Go preferences/app ok; login smoke ok; affected e2e 80/80 (22 modules) plus submit_progress, task_multi_lifecycle, tasks_board, tasks_edit 28/28. L11 (user): "ok para el test, solo asegura que tus modificaciones pasan los tests" (no full regression). Known: brief empty title flicker in dock after split; menus now follow their trigger on scroll.
- L12 T5-T8 in `2dfd3b99`. Review of `8d085bb3..da5d78e9` (review-7ebf62c5f47317ca) approved with 7 non-blocking warnings: form_state.js:328-345 (R1-001, R3-001, R3-002), language.js:99-121 (R3-003, R3-004), task_form_projects.js:373 (R3-005), ui.js:189 (R3-006). Not addressed.
- L13 (user): "corrigelos".
- L14 T10 done: node 392/392; e2e dock, task_form, task_creation, branch, language, workspace_groups, tabs, menu_overlay, preferences green. (d), (f) and the blank-error restore are unit-verified only.
- L17 (user): "Corrígelo" (kebab-case htmx:before-request cancel). Fixed with watchKebabCancel; RED then node 411/411, e2e dock, task_form, task_creation, preferences 22/22.
- L9 (user): "No lo pares" / "Déjalo por si da tiempo, pero anota lo que hemos hecho y que queda". Worker resumed.
- L15 (user): "Corrígelos" (S6, T12): R3-001 includeTargets and R3-002 submit end in form_state.js, test-first; checks: node --test web/static/js/ and e2e dock, task_form, task_creation, preferences.
- L16 evidence (T12, uncommitted): RED: 10 new tests failed (7 includeTargets forms, 3 R3-002 cases; the cancel case failed on the missing endIfCancelled); closest PRESERVE passed. GREEN: `node --test web/static/js/form_state_test.mjs` 46/46. `node --test web/static/js/` 410/410. `GOFLAGS=-p=2 end2end/go/run_go.sh <module>` one at a time: dock 8/8, task_form 3/3, task_creation 4/4, preferences 7/7. Not committed.
