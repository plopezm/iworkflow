# Embedded SearXNG

iWorkflow runs its own SearXNG so bots can search the web with no setup.

## Specs

- S1: "Embeber SearXNG dentro de iWorkflow, via API o via lanzando instancia secundaria, siempre y cuando haya un bot activo. La idea es que tenga búsquedas de forma automática".
- S2: Automatic install ("Instalación automática en venv"): the first time it is needed, a pinned SearXNG is downloaded into `IWF_HOME` (checksum verified) and installed in a venv made with `python3`. A failure is reported, not retried in a tight loop.
- S3: The instance runs while there is at least one bot that is not paused and has the `web` toolset ("Haya un bot no pausado con web"), and stops when none is left or the app shuts down. It listens on `127.0.0.1` only, on a free port, with JSON enabled and a random secret key.
- S4: A saved provider (SearXNG URL, Brave, Tavily, Exa) takes precedence: the managed instance is not started and searches go to the saved one. With none saved, `web_search` uses the managed instance; while it is not ready the error says why.
- S5: The web search tab shows the state of the managed instance (off, installing, starting, running, failed) and refreshes it with morph. `IWF_SEARXNG=off` disables it. Tests never download or launch it. English and Spanish texts and docs.
- S6 (optional install): "Como se instalan paquetes de pip, el instalador debe ser opcional y ser preguntado al iniciar la app sin nunca se ha configurado o preguntado de configurar, igual que el idioma, agentes, …". A startup dialog after language, agent and mode, only when never answered, no search provider saved and IWF_SEARXNG is not off. Nothing is downloaded without a yes. The answer is persisted and can be changed on the web search tab. S2/S3 apply only after a yes; the install still happens when a bot first needs it, and the dialog says so.
- S7 (R4-003): "el R4-003 debe gestionarse en windows y macOS también, aunque sea con un handler al cerrar sino se puede como en Linux". No SearXNG (or pip) process survives the app on Linux, macOS or Windows, also when the app is killed: the child exits when the pipe from the app closes. The managed instance runs on Windows too.
- S8 (R1-001, R1-002, R4-001): requirements installed with `--require-hashes` from an embedded lock; a working installation is removed only after its replacement succeeded; the health check confirms the listener is the launched child.
- S9 (R3-002, R4-002): an install is cancelled when the demand ends; failures and unexpected exits are written to the app log with the server log tail.
- S10: "corrige todos los hallazgos": every review finding still open. Engine: context errors stay matchable (fa96 R3-003), a cleanup failure does not fail Install (fa96 R4-001), interrupted build folders are removed (fa96 R4-002), no PID-reuse kills on Windows and tests for the descendant walk (a1e8 R1-001, R3-002), identical python versions tried once. Rest: honest web_search message while off (first review R3-001), a failing consent read installs nothing (1fc2 R3-002), Start's context does not own the process (844804 R4-002), no personal path in e2e launchers (a1e8 R3-003).

## Tasks

- [x] T1 (S2, S3) managed instance adapter: install, start, stop
- [x] T2 (S3, S4) supervisor use case, search fallback, wiring, config
- [ ] T3 (S5) status on the web search tab, docs, e2e environment
- [x] T4 (S6, S9) consent dialog, web tab toggle, supervisor gating, cancel and logging
- [x] T5 (S7, S8) engine: lock with hashes, parent watchdog, Windows, safe replacement, listener check
- [x] T6 (S10) open review findings

## Log

- L1: "Embeber SearXNG dentro de iWorkflow, via API o via lanzando instancia secundaria, siempre y cuando haya un bot activo. La idea es que tenga búsquedas de forma automática"
- L2: user chose "Instalación automática en venv" and "Haya un bot no pausado con web".
- L3: exploration: a SearXNG URL can already be saved on the web search tab; no docker/podman/uv on this machine, Python 3.14.10.
- L4: T1 verified against the real release (install 8 s, start < 1 s, JSON results); commit 118685a0, first review slice (~720 lines). Trial: venv 148 MB, ~95 MB RSS.
- L5: T2 (5ec21c7f) and T3 verified: go test -race on bots, tests/modules/bots, app, config ok; e2e bots_settings_screens 21/21; real smoke through the module (bot with web -> running -> results, no process left). Not covered: the sample environment file does not list IWF_SEARXNG (access blocked by the safety policy).
- L6: independent verify found: demand not re-read after install/start; broken venv trusted; RemoveAll of the whole searxng folder; surviving grandchild; Pdeathsig without thread lock. All fixed. Accepted limits: requirements are version-pinned but without hashes; no health check after start.
- L7: native review review-eda0f6f49896bfbf approved and acknowledged (7 non-blocking findings R1-001..R4-003, left as later work). Nothing pushed.
- L8: "Corríge los que tenga sentido, el R4-003 debe gestionarse en windows y macOS también, aunque sea con un handler al cerrar sino se puede como en Linux. Como se instalan paquetes de pip, el instalador debe ser opcional y ser preguntado al iniciar la app sin nunca se ha configurado o preguntado de configurar, igual que el idioma, agentes, …"
- L9: R3-001 not fixed: paused bots are refused by chat, scheduler and run_bot, so the message cannot be reached that way.
- L10: T4 and T5 implemented. Linux verified (real install, app killed, no child left); Windows and macOS only cross-compiled. T4 tests were mostly written after the code (no RED evidence).
- L11: second verify found: stale toggle, venv outside the watchdog, exit log without tail, Windows stdin hang risk. Fixed. 10 s shutdown with a page open is pre-existing (SSE), not changed.
- L12: follow-ups reviewed and approved in slices (review-fa96cb8452c6d6e3, review-1fc2e969b39b14ef, review-844804681dadb216, review-a1e8afdc3f96f56e; python3 preference fixed in f1c00eb3). Final verify of f1c00eb3 passed on Linux; Windows/macOS not run. Left: identical python versions try a failing install twice; advisory findings. Nothing pushed.
- L13: "corrige todos los hallazgos"
- L14: T6 done. Windows process code still not run on Windows.
- L15: reviews review-6b8ad97ce6414cb9 and review-3410d10adcde4365 approved; b254baea fixes the two findings of the first. Open: Windows process code untested on Windows; R4-001 of the last review needs no change (every start runs cleanup again).
- L16: Windows path run under wine with official Windows Python: fixed start without git and orphaned grandchildren (job object); skipped young build folders are logged. Real Windows not tried.
