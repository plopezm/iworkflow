# Bots UI redesign
Implement artboard `design/bots-shell/01-bots.html` in the Go/templ/htmx stack. Tokens: `design/system.md`.

## Specs
- S1: "Implement the design artboard design/bots-shell/01-bots.html" — "Use the artboard as the visual spec: map its parts to the project's existing components and styles, and do not copy the artboard HTML verbatim." App sidebar and dock tab bar stay as they are.
- S2: Opaque surfaces. Every bots screen (list, bot screens, providers, permissions, web search) paints a solid `--c-bg` page with solid `--c-surface` cards (`.sidebar-card` language: header, hairline, rows). No translucent panel behind text, whatever `--glass-n` is. Secondary text stays readable. Nothing outside the bots screens changes. ("No se ve bien con las transparencias y la organización es pésima")
- S3: Global section row "Mis bots · Proveedores · Permisos (n) · Búsqueda web" (`.tab`/`.tab-selected`), n = open permission requests, omitted when 0. Only the panel morphs.
- S4: Mis bots: intro line, "+ Nuevo bot" primary, bot cards (name, status badge, first line of the system prompt, model · workdir, "Chat" and "Configurar" buttons); empty state "Aún no hay bots" with "Crea un bot y asígnale un directorio de trabajo." / "Antes necesitas un proveedor de chat." and "+ Nuevo bot" and "Configurar proveedores".
- S5: Bot header "‹ Bots", name, status badge, model; one tab row "Chat · Conocimiento · Automatizaciones · Conexiones · Historial · Ajustes". Only the panel morphs.
- S6: Chat: pending-permissions banner with "Ver permisos", "Conversaciones" card with "+ Nueva", conversation card with transcript using the app `.msg`/`.tool` bubbles, "Pensando…" + "Detener", composer.
- S7: Conocimiento: "Memoria" and "Skills" cards on one tab, editors as today. Automatizaciones: "Tareas programadas" and "Ejecuciones" cards. Conexiones: "Servidores MCP" card with test panel; editor shows only the fields of the chosen kind. Historial: "Cambios" card with undo confirm.
- S8: Ajustes: bot form in two columns (status next to name), "Excepciones de red" card, "Eliminar bot" card. Providers: list plus editor side by side. Permissions: "Pendientes", "Concedidos", "Decididos" cards. Web search: one card.
- S9: No new actions and no lost ones (translated UI copy keeps both languages of the i18n messages). Permissions are answered on the Permisos section; chat only shows the banner.
- S10: Morphing everywhere (AGENTS.md 3.5): no full page loads, `morph:` swaps, stable ids, existing polling and `data-*` hooks keep working; narrow screens (390px) have no horizontal overflow.

- S11: (decision 2) "Cambiar de pestaña dentro de un bot: se pierde lo que estuviera a medias, como un texto sin guardar o una confirmación de «Deshacer» abierta" must no longer happen: unsaved text, open editors, open confirmations and expanded details of a bot tab survive switching tabs and coming back; the panel still shows current server data, always through morph ("todo con morphing"). Decision 1 (sidebar/"‹ Bots" keep the last section) is not applied.

## Tasks
- T1 (S2, S3, S5, S10): shared page surface, section row and bot header/tabs, morph navigation. Route: worker. Commit: debd01c5
- T2 (S4): bot list cards and empty state. Route: worker. Commit: 373d6f3c
- T3 (S6): chat panel. Route: worker. Commit: 02d7d5fb
- T4 (S7): knowledge, automations, connections, history panels. Route: worker. Commit: 0602b953
- T5 (S8): settings, providers, permissions, web search. Route: worker. Commit: 1517299a
- T6 (S1-S10): Playwright `end2end/go/bots_ui.e2e.cjs`, regression and visual comparison with the artboard. Route: verify. Commit: e76f926b

- T7 (S11, S10): keep bot tab state across tab switches. Route: worker. Commit: 36ce0ab2

## Log
- L1: "Implement the design artboard design/bots-shell/01-bots.html ... Title: Superficie opaca y una fila de pestañas. Tradeoff: Fiel a la app actual; la zona de bots deja de ser translúcida ... This handoff itself commits nothing." Earlier requests: "Quiero hacer un rediseño de la UI de bots, maximizando el UX y la elegancia de la interfaz, manteniendo el morphing."; "No me gustan ninguna, no se adecua al diseño actual pero mejorándolo para que sea mejor mira el actual. No se ve bien con las transparencias y la organización es pésima".
- L2: Decisions: bots have no description field, so the card line is the system prompt's first line (no schema change). Chosen artboard is `design/bots-shell/01-bots.html`; `design/bots-workspace/` was rejected. Progress is reported with `gentle_design` handoff on `bots-shell/01-bots.html`.
- L3: T1-T3 committed (debd01c5, 373d6f3c, 02d7d5fb); slice boundary: slice 1 = T1-T3, slice 2 = T4-T6. "Ver permisos" replaces "Revisar permisos": e2e in end2end/go (bots_chat, bots_s15, bots_app_control_chat) still use the old name; T6 updates them.
- L4: T4 0602b953, T5 1517299a. Accepted per artboard: Ajustes opens the form (no summary/Editar), Cancel returns to the list, save keeps the form. e2e/go breaks: "Editar" in [data-bot-detail] (bots, bots_app_control_settings), cancel return in bots_bot_screens, "Programaciones" in bots_app_control_chat.
- L5: T6 e76f926b. Bots e2e 160/160 and bots_ui 7/7, go test ./... ok, lint/vet/gofmt clean, node 481/481. Open for the user: sidebar "Bots"/"‹ Bots" keep the last section; switching panels discards transient state (undo question, drafts).
- L6: "Sisi, todo con morphing. De mis decisiones, aplica la 2"
- L7: T7 36ce0ab2, e2e bots 169/169, node 498/498. Not verified: open editor beside refreshed list, in-flight saves landing while hidden.
