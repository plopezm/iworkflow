# Arquitectura de iworkflow

> 🇬🇧 English version: [ARCHITECTURE.md](ARCHITECTURE.md)

Un mapa del código de iworkflow: dónde vive cada cosa, cómo se conecta y cómo ampliarlo. El comportamiento del producto está en [README.es.md](README.es.md) y en las páginas de [docs/es/](docs/es/getting-started.md) (espacio de trabajo y ciclo de vida, integraciones, configuración, producción, escritorio, móvil); las reglas de código y de proceso están en [AGENTS.md](AGENTS.md). Las rutas son relativas a la raíz del repositorio, y los diagramas usan [Mermaid](https://mermaid.js.org/).

## Contenido

1. [Visión general](#1-visión-general)
2. [Estructura del repositorio](#2-estructura-del-repositorio)
3. [Reglas de arquitectura](#3-reglas-de-arquitectura)
4. [Arranque y composition root](#4-arranque-y-composition-root)
5. [Anatomía de un módulo: `tasks`](#5-anatomía-de-un-módulo-tasks)
6. [Runtimes de agente](#6-runtimes-de-agente)
7. [Persistencia](#7-persistencia)
8. [Frontend](#8-frontend)
9. [Otros módulos e `internal/core`](#9-otros-módulos-e-internalcore)
10. [Modo relay (maestro y nodos)](#10-modo-relay-maestro-y-nodos)
11. [Configuración y carpeta de datos](#11-configuración-y-carpeta-de-datos)
12. [Tests](#12-tests)
13. [Comandos y cómo añadir una feature](#13-comandos-y-cómo-añadir-una-feature)

---

## 1. Visión general

iworkflow es una aplicación web autoalojada que lanza agentes de código con IA en paralelo. Cada tarea ejecuta un agente en su propio **git worktree**; el usuario revisa el diff y lo integra o lo descarta.

- **Backend:** Go, `net/http` + `chi`. Dos binarios de servidor (`cmd/iworkflow` para la app de escritorio, `cmd/iworkflow-server` sin interfaz) que comparten el arranque en `internal/serverboot`, más el binario del nodo relay (`cmd/irelay`) para el modo relay, sin CGO salvo el reconocedor de voz opcional (build tag `sherpa`).
- **UI:** renderizado en servidor con `templ`, interactividad con `htmx`, Tailwind CSS. JavaScript propio solo donde htmx no llega (terminal, editor, diffs, dock), siempre bajo `web/static/`.
- **Datos:** SQLite (`modernc.org/sqlite`, Go puro) con consultas generadas por `sqlc`; migraciones SQL al estilo `goose`, embebidas en el binario.
- **Tiempo real:** SSE para los eventos de las tareas y los refrescos, WebSocket para los terminales.
- **Escritorio:** `electron/` envuelve el mismo servidor en una ventana; es una carcasa, no una segunda implementación.
- **Relay:** una tarea puede ejecutarse en otro PC a través de un nodo `irelay`. El maestro conserva la base de datos, la UI y todas las credenciales de git (sección 10).

## 2. Estructura del repositorio

```text
cmd/iworkflow/          binario del servidor de escritorio: main (estampa la versión)
cmd/iworkflow-server/   binario del servidor sin interfaz: main (mismo arranque, nunca abre el navegador)
internal/serverboot/    el arranque compartido: flags, listener HTTPS (secure.go), configuración del log, movimiento de la carpeta de datos (movehome.go), hook de agentes (side_channel.go)
cmd/irelay/             nodo relay: flags, bloque de arranque, el comando oculto de hooks (sección 10)
internal/
  app/                  composición de todos los módulos, router, shell, puentes entre módulos
  core/                 código transversal; nunca importa internal/modules; relayproto/ es el protocolo maestro-nodo
  irelay/               el nodo relay (sección 10): handlers HTTP, roots, pty, eventos y hooks de agente
  modules/<feature>/    un slice vertical por feature (sección 3)
docs/                   documentación de usuario (docs/*.md, docs/es/*.md), los GIFs (docs/media/) y las capturas (docs/screenshots/)
web/                    tailwind.css y recursos estáticos (web/static/: CSS compilado, JS)
electron/               carcasa de escritorio (decisiones de ventana translúcida en src/window-style.js) e instaladores de Windows/macOS/Linux
tests/modules/<f>/      tests de integración por módulo (SQLite temporal)
end2end/                suites Playwright; end2end/go/run_go.sh las ejecuta contra el servidor Go
scripts/                utilidades de empaquetado (stage_server.sh, copy_sherpa_libs.sh) y el grabador de los GIFs de la documentación (ver docs/media/README.md)
```

Las migraciones están en `internal/core/db/migrations/` (embebidas en el binario).

## 3. Reglas de arquitectura

Arquitectura hexagonal con slicing vertical. Cada feature es un paquete bajo `internal/modules/<feature>/`:

```text
domain/        models/ errors/ ports/{inbound,outbound}   Go puro
application/   un fichero por caso de uso (Execute(ctx, input))
infrastructure/
  adapters/inbound/    handlers HTTP + dto/
  adapters/outbound/   persistence/ (sqlc), api/, storage/, git/, runtime/, ...
  di/<feature>_module.go   construye adaptadores y casos de uso, expone Routes(r chi.Router)
presentation/  state/ pages/ components/   vistas .templ
```

Dirección de las dependencias (se verifica con `depguard` en `.golangci.yml`):

| Capa | Puede importar |
|---|---|
| `domain` | `domain` y la stdlib sin I/O |
| `application` | `domain` |
| `infrastructure` | `domain`, `application` |
| `presentation` | llega a `application` solo a través de handlers y DTOs |
| `internal/core` | nunca `internal/modules` |

Los puertos outbound (interfaces) viven en `domain/ports/outbound/` y se implementan en `infrastructure`; los inbound solo existen cuando un caso de uso necesita un contrato explícito. Los módulos no se importan entre sí: lo que uno necesita de otro se expone con un puerto de dominio y se mapea en `internal/app` (ver `internal/app/bridges.go`). El modo relay es el caso más grande de esto: los puertos de nodo de `tasks`, `terminal` y `project_tree` se enlazan en `internal/app` (sección 10). Todo método de I/O recibe `context.Context` como primer argumento, y el tiempo y los ids se inyectan.

## 4. Arranque y composition root

```mermaid
flowchart LR
  main["internal/serverboot (ambos main)"] --> env[".env + configuración del log"]
  env --> cfg["config.FromEnv"]
  cfg --> db["db.Open + db.Migrate"]
  db --> prefs["cargar preferencias"]
  prefs --> app["app.New: construir módulos"]
  app --> http["listener HTTPS (autofirmado o IWF_TLS_CERT/KEY)"]
```

1. `main` carga el `.env` de la carpeta de trabajo, abre el log (`$IWF_HOME/logs/iworkflow.log`, rotado por tamaño) y procesa los flags (`internal/core/launch`).
2. `serve` lee la configuración (`internal/core/config`), abre SQLite y aplica las migraciones embebidas.
3. Las preferencias guardadas (acceso a la red, puerto, token) deciden la dirección de escucha, salvo que `--addr` / `IWORKFLOW_ADDR` la fije (`internal/core/listen`).
4. `app.New` (`internal/app/app.go`) construye un `Module` por feature mediante su `di.NewModule(deps)` y reúne sus `Routes`. También es dueño de los puentes entre módulos, de la página shell y de los bucles en segundo plano (grafo de tareas, reanudación, limpieza).
5. El listener HTTPS (`internal/core/tlsx`) sirve la aplicación en el puerto de escucha; solo `IWF_TLS=off` (tests y CI) sirve HTTP plano en su lugar. El apagado espera a todas las goroutines; una petición de reinicio desde la UI sale con código 75 si `IWF_SUPERVISED` está definida (`internal/core/restart`).

No hay estado global ni framework de DI: las dependencias viajan por constructores, y la `*sql.DB` nunca llega a un handler.

## 5. Anatomía de un módulo: `tasks`

`tasks` es el módulo más grande y muestra todo el patrón (`internal/modules/tasks/`).

- **Dominio** (`domain/models`): `Task` y sus value objects (`TaskStatus`, prioridad, límites de recursos, opciones del agente, adjuntos, grafo de tareas, límite de uso). Valores de estado: `backlog`, `starting`, `running`, `idle`, `finishing`, `awaiting_review`, `merged`, `discarded`, `conflict`, `failed`, `interrupted`, `rate_limited`.
- **Puertos** (`domain/ports/outbound`): `TaskRepository`, `TaskGraphRepository`, `AgentRuntime`, `Worktree`, `AgentCatalog`, adjuntos, eventos, proyectos relacionados y los puertos de nodo del modo relay (sección 10).
- **Casos de uso** (`application`): uno por fichero, p. ej. `create_task`, `finish_task`, `discard_task`, `add_task_dependency`, `get_task_graph`, `prune_merged_tasks`.
- **Inbound** (`infrastructure/adapters/inbound`): handlers por recurso (tablero, detalle, diff, formulario, compositor, ficheros, grafo, subagentes), `sse.go` para el stream en vivo y `dto/`.
- **Outbound** (`infrastructure/adapters/outbound`): `persistence` (sqlc), `git` (worktrees y merge), `runtime/{pi,claude,cursor,agy}`, `events`, `files`, `storage`, `probe` y `host` (el router de worktrees y los hosts relay, sección 10).
- **Segundo plano** (`infrastructure/background`): bucles que arrancan las tareas cuyas predecesoras están integradas, reanudan las interrumpidas y las detenidas por un límite de uso (`rate_limited`, que se reanudan cuando la ventana se renueva), y limpian las integradas. `internal/app/tasks_loops.go` es dueño de sus goroutines.
- **Hooks de ciclo de vida** (`application/lifecycle_hooks.go`): antes y después de que una tarea arranque o termine, el ciclo de vida pide al puerto `task_hooks` los hooks que hay que ejecutar; el puente vive en `internal/app` (sección 9).
- **Presentación** (`presentation/{state,pages,components}`): páginas templ de creación, detalle, diff y edición.

Arrancar una tarea, de principio a fin:

```mermaid
sequenceDiagram
  participant B as Navegador (htmx)
  participant H as Handler
  participant U as Caso de uso
  participant G as Git worktree
  participant R as Runtime del agente
  B->>H: POST start
  H->>U: Execute(ctx, input)
  U->>G: crear worktree en una rama nueva
  U->>R: Start(task, spec)
  R-->>U: eventos (texto, herramientas, diálogos)
  U-->>B: SSE "changed" / "activity"
```

Cuando el agente termina, la tarea pasa a `awaiting_review`; integrar hace `--no-ff` (si hay conflicto, aborta y pasa a `conflict`), y descartar elimina el worktree.

### Preguntas laterales (btw)

Una pregunta btw bifurca la sesión de la tarea y nunca toca la conversación principal: la bifurcación usa `--fork-session` y `--no-session-persistence`, y no está en el registro de procesos, así que al agente principal nunca se le envía una señal.

| Pieza | Dónde | Función |
|---|---|---|
| Puerto `BtwRuntime` | `domain/ports/outbound` | `Ask(ctx, taskID, cwd, question, sink)` emite eventos `BtwDelta` y termina con exactamente un evento final: `BtwDone` (con tokens) o `BtwFailed` |
| Bifurcación de Claude | `runtime/claude/btw_runtime.go`, `btw_stream.go` | `claude -p --continue --fork-session --no-session-persistence --tools "Read,Grep,Glob" --strict-mcp-config --output-format stream-json`, en el worktree y con la pregunta tras `--`. Su grupo de procesos se mata al terminar el contexto |
| Bifurcación de pi | `runtime/pi/pi_btw_runtime.go`, `pi_btw_args.go`, `pi_btw_stream.go` | `pi -ne -ns [-e <extensión del proveedor>] --fork <fichero de sesión> --session-dir <temporal> --tools read,grep,find,ls --mode json -p`, un proceso por pregunta, la pregunta por stdin, en el worktree. La carpeta temporal de sesión se borra al terminar y el grupo de procesos se mata al terminar el contexto. Una instancia sirve a `pi` y otra a `gentle-shell`, cada una con su binario |
| Bifurcación de Codex | `runtime/codex/btw_runtime.go`, `btw_protocol.go`, `btw_process_unix.go` | `codex app-server --disable=<funcionalidades>`, un proceso por pregunta: `initialize`, después `thread/fork` del hilo del chat (`ephemeral`, `sandbox: read-only`, `approvalPolicy: untrusted`, `excludeTurns`) y `turn/start` con la pregunta en la bifurcación. Los permisos se rechazan y las peticiones desconocidas se rechazan. El grupo de procesos se mata al terminar la respuesta o al cancelar el contexto. Un hilo que codex ya no tiene es `ErrBtwSessionGone`, así que quien llama olvida la sesión |
| Router | `runtime/agent_runtime_router.go` | Despacha por runtime, igual que `AgentRuntime`: `WithBtw` registra un `BtwRuntime` por id de runtime, y `Start` fija el adaptador btw del runtime con el que la tarea se ejecuta en chat. Una tarea de terminal, o un runtime sin uno, hace que `Ask` devuelva `ErrBtwUnsupported`; `AgentRuntime` no se amplía |
| `application.Btw` | `application/btw.go` | Gestor en memoria: un hilo por tarea, un turno en streaming a la vez, `Snapshot` devuelve copias. Cada bifurcación corre en una goroutine que posee; `Discard` la cancela y espera; `forget` hace lo mismo y además borra las preguntas guardadas (en `OnSessionDropped`: descartar, restablecer a pendientes, sesión nueva); `Close` se ejecuta al apagar (`CloseBtw`, antes de `StopAgents`). Un seguimiento lleva los últimos 6 turnos respondidos, con respuestas recortadas a 2000 runas |
| Handlers | `inbound/btw_handlers.go` | `POST /tasks/{id}/btw` (campo `message`) pregunta y responde con el hilo; `GET` responde con el hilo, o con el placeholder vacío; `DELETE` lo descarta. Los rechazos son 400 (pregunta no válida), 404 (no existe la tarea), 409 (sin capacidad, tarea no ejecutable, ocupado) o 500 (inesperado, registrado, con texto genérico) |
| Capacidad | `models.AgentCapabilities.Btw` | La fijan los adaptadores de claude, pi, gentle-shell y el chat de codex. Sin ella, el composer no ofrece el modo btw (`CanBtw`). El composer no tiene botón btw: Alt+B y un `/btw ` al principio entran en el modo |
| Almacén | `persistence/task_btw_question_repository.go`, migración `20261222100000_create_task_btw_questions.sql` | Tabla `task_btw_questions`: una fila por pregunta, escrita al preguntar (en streaming) y cerrada una vez con su respuesta o su fallo. Las filas se borran en cascada con su tarea, y descartar, restablecer a pendientes o empezar una sesión nueva las borra (`DeleteByTask`, mediante `forget`). Al arrancar, las filas que un reinicio dejó en streaming pasan a fallidas (`ReconcileInterrupted`) |
| Lista y respuestas | `inbound/btw_questions_handlers.go`, `presentation/components/btw_questions.templ` | Pestañas del panel `/tasks/{id}/questions` (una tarjeta por pregunta) y `/tasks/{id}/questions/{qid}` (la respuesta). La caja de preguntas envía `POST /tasks/{id}/questions-ask`; la entrada btw de las acciones es `GET /tasks/{id}/btw-entry`. Una pregunta aceptada por cualquiera de las dos vías responde `HX-Trigger: btw-questions-changed`, que refresca la lista y la entrada |

El hilo lo dibuja `BtwSlot`, hermano del contenedor de la transcripción y no hijo de él: la transcripción se refresca con morph en cada actividad y lo eliminaría. Mientras un turno se escribe, el hilo consulta `GET` cada 600 ms (`hx-sync="this:replace"`, `hx-swap="morph:outerHTML"`). `web/static/js/btw.js` mantiene el estado de desplegado y la selección de texto a través de cada morph, y gestiona teclas, copia y el paso de una respuesta al composer; las preguntas, las respuestas y los descartes son siempre peticiones al servidor. La página de detalle restaura el hilo desde `Snapshot` al recargar.

La lista y sus respuestas se leen del almacén, no del hilo: `Btw.Questions` las lista de la más reciente a la más antigua y `Btw.Question` lee una (una pregunta de otra tarea no se encuentra). La pestaña de la respuesta lee el texto en vivo de su turno mientras el hilo lo tiene, porque el almacén guarda la respuesta solo cuando termina. La lista y la entrada se refrescan con el stream de la tarea y con `btw-questions-changed`; solo consultan cada 600 ms mientras una respuesta se escribe.

## 6. Runtimes de agente

Todo runtime implementa el puerto `AgentRuntime` y declara sus capacidades con honestidad (diálogos, reanudar, selección de modelo, niveles de razonamiento, steer, follow-up, subagentes, preguntas laterales btw). `runtime/agent_runtime_router.go` elige el adaptador por id de runtime; `runtime/agent_process.go` reúne lo que comparten los agentes que son procesos hijo (shell de login con `exec`, entorno limpio, límites de recursos, parada supervisada).

| Runtime | Binario | Protocolo | Notas |
|---|---|---|---|
| `gentle-shell`, `pi` | `IWF_GENTLE_SHELL_BIN`, `IWF_PI_BIN` | RPC JSONL (`runtime/pi`) | Capacidades completas, incluidos steer, follow-up, la actividad de subagentes (widget `gentle-agents`) y las preguntas laterales btw (sección 5). |
| `claude` | `IWF_CLAUDE_BIN` | `claude -p` stream-json por stdio (`runtime/claude`) | Las peticiones de permiso se convierten en diálogos; se lanza con `acceptEdits`; lee el `AGENTS.md` del worktree. Modelos: alias estáticos. Las preguntas laterales btw bifurcan su sesión (sección 5). |
| `cursor` | `IWF_CURSOR_BIN` | ACP, JSON-RPC 2.0 (`runtime/cursor`) | El id de sesión de cada tarea se guarda en `$IWF_HOME/cursor-sessions/<tarea>` para reanudar con `session/load`; la lista de modelos la da el propio agente. |
| `agy` | `IWF_AGY_BIN` | ACP, JSON-RPC 2.0 (`runtime/agy`) | El id de sesión de cada tarea se guarda en `$IWF_HOME/agy-sessions/<tarea>` para reanudar con `session/load`; la lista de modelos la da el propio agente por ACP. Admite niveles de razonamiento (*thinking*). |

Cada codec traduce entre el formato de cable del runtime y los tipos de dominio `AgentCommand` / `AgentEvent`, de modo que los casos de uso y la UI no conocen el protocolo.

**Añadir un agente:** implementa `AgentRuntime` en `runtime/<agente>/`, regístralo en el router con su id de runtime, añade la variante a `AgentRuntime` en `agent_settings` (y a su binario o catálogo de modelos), y pruébalo con un proceso falso (`tests/fixtures/`) más tests de mapeo del protocolo. El dominio, los casos de uso y la UI no cambian.

## 7. Persistencia

- Fichero SQLite `$IWF_HOME/workspaces.db`, abierto por `internal/core/db` en modo WAL con timeout de bloqueo. Las migraciones son ficheros SQL en `internal/core/db/migrations/`, embebidos y aplicados al arrancar (`-- +goose Up` / `Down`); `goose redo` debe funcionar con cada una nueva.
- Cada módulo es dueño de su acceso al esquema: las consultas están en `persistence/queries/*.sql`, `persistence/sqlc.yaml` configura `sqlc` y el código generado va a `persistence/gen/`. Los repositorios mapean filas a modelos de dominio; los tipos generados no salen del paquete. Nunca se construye SQL concatenando cadenas.
- Lo que no pertenece a la base de datos vive en la carpeta de datos: worktrees de las tareas, adjuntos, biblioteca de `AGENTS.md`, ids de sesión de Cursor y el modelo de voz.
- El modo relay añade la tabla `relay_nodes` y las columnas `node_id` y `result_pending_since` de `tasks` (sección 10).

## 8. Frontend

- El **servidor es la fuente de verdad**. Un handler devuelve un fragmento templ cuando llega `HX-Request` y la página completa en otro caso; el estado de la pantalla es un view-model que construye el handler (`presentation/state`).
- Las páginas se abren como pestañas del **dock** (`internal/core/dock`): un árbol de grupos divisibles, cada uno con sus pestañas; `internal/core/urlpath` codifica las rutas de fichero en las URL de las pestañas.
- Las actualizaciones en vivo usan un único stream SSE por página (`/api/tasks/events`) y `internal/core/refresh` / `internal/core/notify` para avisar entre módulos de que un dato ha cambiado. Los terminales usan un WebSocket (`terminal/.../terminal_ws.go`) que solo acepta peticiones del mismo origen.
- El JavaScript del navegador vive en `web/static/js/`, con tests en Node plano; el CSS se compila desde `web/tailwind.css` a `web/static/app.css`.
- La **apariencia** es estado del servidor: `preferences` la guarda, `internal/core/web` instala un `AppearanceSource` que se ejecuta una vez por petición, y el shell la dibuja como `data-theme`, `data-palette`, `data-glow` y variables CSS (`--glass-bg`, desenfoque, tinte de ventana) en `<html>`, de modo que el primer pintado ya tiene el aspecto correcto. Las tarjetas (`internal/core/components/appearance_card.*`, `palette_picker.templ`, `theme_toggle.templ`) las gobierna `web/static/js/appearance.js`, que guarda a través de los endpoints de preferencias y conserva el aspecto anterior si el guardado falla. Los rangos de los controles y sus valores por defecto vienen del dominio, nunca del cliente.
- Los textos se localizan con `internal/core/i18n` (idioma por petición, mensajes por módulo).

## 9. Otros módulos e `internal/core`

| Módulo | Función |
|---|---|
| `workspaces` | Registrar, editar y borrar workspaces; explorador de directorios. |
| `tasks` | Ciclo de vida de las tareas, tablero, grafo, diff, eventos (sección 5). |
| `terminal` | Terminales PTY (`creack/pty`) por WebSocket. Una tarea que se ejecuta en un nodo irelay abre su terminal a través del nodo (sección 10). |
| `agent_settings` | Runtime, modelo, razonamiento y límites por workspace. |
| `agents_files` | Biblioteca de `AGENTS.md` e instalación en un workspace. |
| `project_tree` | Árbol de ficheros, editor, estado, stage y commit de git de un proyecto. El árbol y los ficheros de una tarea en un nodo se leen a través del nodo (sección 10). |
| `code_hosting` | Merge/pull requests y estado de CI de GitLab y GitHub. |
| `jira` | Importación desde Jira Server / Data Center, carriles, conversión en tareas. |
| `preferences` | Idioma, acceso a la red, puerto, token de acceso, petición de reinicio, y la **apariencia** (esquema de color, paleta, transparencia de paneles/desenfoque/ventana, burbujas, resplandor), guardada en SQLite y servida por `appearance_handlers.go`. |
| `open_with` | Lanzadores externos y selector de ejecutables. |
| `transcription` | Dictado por voz con sherpa-onnx (Qwen3-ASR). |
| `task_hooks` | Biblioteca de hooks (script o agente) asignados por proyecto a `task_start` / `task_finish`, antes o después, con una política de fallo (`block`, `warn`, `ignore`), una prueba y un historial de ejecuciones. Los hooks de agente se ejecutan como una sesión de agente efímera (sin fila de tarea ni nodo en el grafo) a través de los puentes de `internal/app/task_hooks_*_bridge.go`, que lo conectan con el módulo de tareas sin importarlo. |
| `usage_limits` | Barra de uso: ventanas de cinco horas y semanal de la suscripción de Claude (credenciales OAuth y endpoint de uso) y de Codex (fichero de sesión más reciente, sin red). Una caché sirve la última lectura correcta como desactualizada cuando un proveedor falla. |
| `engram` | Cliente de solo lectura de la API HTTP local de Engram (`IWF_ENGRAM_URL`): número de memorias por workspace y memorias recientes por tarea. Desactivado si la variable no está definida. |
| `workspace_groups` | Grupos con nombre de workspaces: crear, renombrar, borrar y ordenar; la lista muestra cada workspace bajo el encabezado de su grupo. |
| `workspace_branches` | Lista y gestiona las ramas del repositorio de un workspace (locales y remotas, sin bloquear por un fetch) para el selector de rama base y el gestor de ramas. |
| `memories` | Navegador de solo lectura de las memorias de un workspace (lista y detalle, contenido en Markdown) sobre un puerto `MemoryProvider` que el cliente de Engram satisface a través de `internal/app`. |
| `logs` | Tarjeta que consulta periódicamente la cola del log de la aplicación (`get_logs`, `/logs/card`). |
| `data_home` | Tarjeta de ajustes que pide mover la carpeta de datos; el movimiento en sí se ejecuta al arrancar (ver más abajo). |
| `relay_nodes` | Registro de los nodos irelay (dirección, huella fijada, habilitado), su sondeo de salud y la huella del maestro que muestra la tarjeta de ajustes (sección 10). |

| Paquete de `internal/core` | Función |
|---|---|
| `config`, `env` | Configuración del proceso (`.env`, `IWF_*`) y entorno de los procesos hijo. |
| `db`, `logfile`, `logx` | SQLite y migraciones; log rotado por tamaño; utilidades de `slog`. |
| `web`, `components`, `site`, `browser` | Contrato `Module`, middlewares, componentes templ compartidos, recursos estáticos y contrato con el navegador. |
| `listen`, `tlsx`, `launch`, `restart` | Dirección de escucha, TLS, flags y apertura del navegador, reinicio supervisado. |
| `gitx`, `process`, `linediff` | Ejecutor de la CLI de git, parada de árboles de procesos, marcas de cambio por línea. |
| `relayproto` | Protocolo maestro-nodo: handshake y `ProtocolVersion`, fijación de huella con TLS mutuo, framing de streams, DTOs y constantes de rutas (sección 10). |
| `datahome`, `sidechannel` | Puntero de la carpeta de datos y motor de movimiento (sección 11); traducción de los hooks de un agente a eventos de ciclo de vida neutros para el modo Terminal (`claude_hook.go`), compartida por el comando oculto de hooks y el runtime de terminal. |
| `dock`, `i18n`, `markdown`, `urlpath`, `refresh`, `notify` | Shell del workspace, idiomas, Markdown seguro, rutas en URL, avisos de cambio. |

## 10. Modo relay (maestro y nodos)

El modo relay ejecuta una tarea en otro PC. El **maestro** es un iworkflow normal: es dueño de la base de datos, la UI, los repositorios y todas las credenciales de git. Un **nodo** es `irelay` (`cmd/irelay`), un binario sin interfaz que hace lo que le pide el maestro, y solo dentro de las carpetas que permitió su operador. Lo que ve el usuario, cómo se configura y los límites están en [docs/es/relay.md](docs/es/relay.md); el recorrido paso a paso, en [docs/es/relay-how-it-works.md](docs/es/relay-how-it-works.md) (en inglés: [docs/relay-how-it-works.md](docs/relay-how-it-works.md)).

### Componentes y canal

```mermaid
flowchart LR
  subgraph master["Maestro: cmd/iworkflow"]
    ui["UI y casos de uso<br/>tasks, terminal, project_tree, relay_nodes"]
    router["host.WorktreeRouter"]
    relay["host.RelayRemote"]
    local["adaptador git local"]
    db[("SQLite<br/>relay_nodes, tasks")]
    repos["repositorios del maestro<br/>refs/relay/NODO/TAREA"]
    ui --> router
    ui --> db
    router -->|"sin nodo en el contexto"| local --> repos
    router -->|"nodo en el contexto"| relay
  end
  subgraph node["Nodo: cmd/irelay"]
    handlers["handlers de internal/irelay<br/>git, live, tree, lectura, terminal, eventos"]
    roots["Roots: carpetas permitidas"]
    pty["sesiones pty"]
    cache["relay-cache/ dentro de una root<br/>repos de caché, agent-hooks, agent-events"]
    handlers --> roots
    handlers --> pty
    handlers --> cache
  end
  relay ==>|"HTTP/2 sobre TLS mutuo, /relay/v1/..."| handlers
```

El maestro llama al nodo por HTTP/2 sobre TLS mutuo. Cada operación es una petición bajo `/relay/v1/` (`relayproto.BasePath`), y ambos lados fijan el certificado del otro por huella (ver [Límites de seguridad](#límites-de-seguridad)).

### Responsabilidades

| Asunto | Maestro (`cmd/iworkflow`) | Nodo (`cmd/irelay`) |
|---|---|---|
| Tareas, tablero, grafo, estado, base de datos | Es dueño de todo (`tasks`, `relay_nodes`) | Nada. No tiene base de datos |
| Registro de nodos (dirección, huella fijada, habilitado) | Tabla `relay_nodes`, sondeo de salud, tarjeta de ajustes | Nada |
| Repositorios, ramas base, `origin` y sus credenciales | Es dueño; hace fetch de `origin` cuando la base es `origin/X` | Nada. Nunca habla con `origin` y nunca recibe una credencial |
| Código de una tarea | Empaqueta la base en un `git bundle` y lo envía | Verifica el bundle en un repositorio de caché y crea el worktree desde él |
| Worktree y rama de la tarea | Elige la rama y guarda una copia del resultado | Mantiene el worktree dentro de una root permitida hasta que el maestro confirma su copia |
| Agente, modo TUI | Elige el programa, sus flags y el nombre del hook | Ejecuta el programa en una terminal del nodo con su propio entorno y sus logins; escribe la configuración de hooks |
| Diff en vivo, árbol de ficheros y lectura de ficheros de una tarea en curso | Llama al nodo a través de `RelayRemote` | Los calcula sobre el worktree |
| Diff, merge y descarte tras sincronizar el resultado | Los calcula sobre la copia en `refs/relay/<nodo>/<tarea>` | Nada |
| Eventos y hooks del agente | Sigue el stream de eventos del nodo y entrega cada evento al sink de la tarea | Publica las líneas que lee de `relay-cache/agent-events/` |

Los logins de los agentes (Claude, Codex y el resto) se configuran a mano en cada nodo. El maestro nunca distribuye secretos.

### Fronteras entre módulos y composition root

Cada módulo declara los puertos de nodo que necesita; ningún módulo importa `relay_nodes` ni `internal/irelay`. `internal/app` enlaza los puertos con sus implementaciones:

| Módulo | Puerto (fichero bajo `domain/ports/outbound/`) | Implementado por | Enlazado en |
|---|---|---|---|
| `tasks` | `NodeCatalog` (`node_catalog.go`) | `taskNodeCatalog` (`internal/app/task_node_catalog.go`), sobre los casos de uso de `relay_nodes` | `internal/app/app.go` |
| `tasks` | `NodeEndpoints` (`node_endpoints.go`) | `taskNodeEndpoints` (`internal/app/task_node_endpoints.go`), sobre `Lookup` de `relay_nodes` | `internal/app/app.go` |
| `tasks` | `RemoteWorktrees` (`worktree_router.go`), `NodeTransfer` (`node_transfer.go`), `NodeResults` (`node_results.go`), `NodeTree` (`node_tree.go`), `NodeEvents` (`node_events.go`) | `host.RelayRemote` (`host/relay_remote.go`, `host/relay_result.go`); `host.NotReady*` cuando no hay consulta de nodos | `remoteWorktreeHosts` en `tasks/infrastructure/di/tasks_module.go` |
| `tasks` | `NodeBundler` (`node_bundle.go`) | `git.WorktreeAdapter.BundleBase` (`tasks/infrastructure/adapters/outbound/git/bundle.go`) | `StartTask.SetNodeTransfer` |
| `tasks` | `NodeAgents` (`agent_runtime.go`) | `runtime.AgentRuntimeRouter.RunsOnNode` | `StartTask.SetNodeAgents` |
| `tasks` | `NodeAgentTerminal` (`node_agent_terminal.go`) | `nodeAgentTerminal` (`internal/app/bridges.go`), conectado al `RemoteTerminals` del módulo de terminales | `internal/app/app.go` |
| `tasks` | `ResultSyncState` (`result_sync.go`) | el repositorio de tareas (`persistence`), que lo embebe en `TaskRepository` | `tasks_module.go` |
| `terminal` | `RemoteTerminals` (`remote_terminals.go`), `NodeEndpoints` (`node_endpoints.go`) | `remote.Terminals` (`terminal/infrastructure/adapters/outbound/remote/terminals.go`); `terminalNodeEndpoints` (`internal/app/app.go`) | `terminal_module.go`, `internal/app/app.go` |
| `project_tree` | `RemoteWorktreePort` (`remote_worktree.go`) | `nodeWorktreeBridge` (`internal/app/bridges.go`) | `internal/app/app.go` |
| `project_tree` | `RemoteDirectoryReaderPort` (`filesystem.go`) | `taskTreeBridge` (`internal/app/bridges.go`) | `internal/app/bridges.go` |
| `relay_nodes` | `MasterIdentity` (`ports.go`) | `relayMasterIdentity` (`internal/app/relay_identity.go`) | `internal/app/app.go` |

El certificado propio del maestro se carga una vez al arrancar (`internal/serverboot/serverboot.go`) y se entrega a `relay_nodes`, `tasks` y `terminal` como un `relayproto.Identity`.

### Enrutado de host

Los casos de uso no saben si una tarea es remota. Llaman al puerto `outbound.Worktree`, y la composition root les entrega `host.WorktreeRouter` (`internal/modules/tasks/infrastructure/adapters/outbound/host/worktree_router.go`). En cada llamada, el router mira el nodo que lleva el contexto (`outbound.WorktreeNodeOf`, fijado con `outbound.WithWorktreeNode`):

- Sin nodo en el contexto (una tarea local, el caso por defecto): la llamada se ejecuta en el adaptador git local, detrás de la caché de diffs (`git.NewCachingWorktree`).
- Un id de nodo: `outbound.ResolveNodeWorktree` pide a `host.RelayRemote` (`host/relay_remote.go`) el host de ese nodo. `RelayRemote` conecta con el nodo usando su huella fijada y devuelve un `relayWorktree` ligado a él.

Un nodo desconocido o inalcanzable falla con `werrors.ErrNodeNotReady`; el router nunca responde "falso" por un nodo al que no pudo preguntar. `WorktreePath` siempre calcula en este PC. Sin búsqueda de nodos, `host.NotReadyRemoteWorktrees` rechaza todos los nodos.

### Flujo de datos

**Arranque** (`application/start_task.go`)

1. Antes del claim se resuelve el nodo (`ResolveNodeWorktree`): un nodo desconocido o inalcanzable rechaza el arranque sin nada reclamado. Después `checkNodeLaunch` rechaza un lanzamiento en modo chat (`NodeChatUnsupported`), las tareas con varios proyectos o con proyectos relacionados, y un agente que no puede correr en nodos (`NodeAgents.RunsOnNode`).
2. El claim `ClaimTaskForStart` (`persistence/queries/tasks.sql`) solo casa con una fila cuyo `node_id` es el nodo con el que se cargó la tarea.
3. `ensureBaseBranches` comprueba la base en el repositorio del maestro, sin nodo en el contexto. `transferBases` empaqueta cada repositorio con `PrepareNodeBase` (`application/prepare_node_base.go`) a través de `BundleBase`, y lo envía con `TransferBase` a `/relay/v1/git/bundle`.
4. El nodo verifica el bundle y lo trae a su repositorio de caché (`internal/irelay/git_handler.go`). Después `createWorktrees` se ejecuta con `outbound.WithNodeBase` y el nodo en el contexto. El nodo crea el worktree sobre la rama de la tarea y registra la base en su configuración de caché (`branch.<nombre>.iwfbase`), de modo que los diffs posteriores no necesitan estado del maestro.
5. Si fallan los pasos 3 o 4, la tarea vuelve a backlog con el mensaje.

**Ejecución** (`internal/app/bridges.go`, `internal/modules/terminal`)

1. El agente se abre en una terminal del nodo: `nodeAgentTerminal` → `remote.Terminals` → `/relay/v1/terminal`. La petición lleva el nombre del programa, sus flags y el nombre del hook. El nodo resuelve el programa en su propio entorno y responde `program_not_found` si falta (`internal/core/relayproto/terminal.go`).
2. El nodo instala el hook que nombra la petición, desde un registro en `internal/irelay/agent_hooks.go`: `claude` escribe la configuración del agente bajo `relay-cache/agent-hooks/<hex de la ruta del worktree>/`, y los hooks llaman al binario propio del nodo, que añade líneas a `relay-cache/agent-events/<hex>.jsonl`; `pi` (pi y gentle-shell) escribe la extensión que el nodo incorpora (`internal/core/sidechannel`) y fija `IWF_SIDE_CHANNEL` y `GENTLE_SHELL_INTERACTIVE_HOST` en el entorno del programa. El maestro envía solo el nombre del hook: ni ruta ni entorno.
3. `AgentEventProducer` (`internal/irelay/agent_events.go`) sigue ese fichero y publica en el `EventHub` del nodo (`internal/irelay/events.go`).
4. El maestro sigue `/relay/v1/events` a través de `RelayRemote.OpenNodeEvents`, y el bucle `NodeEvents` entrega cada evento al sink de eventos de tareas.

**Finalización** (`application/finish_task.go`)

1. La tarea pasa a `finishing`. `consolidate` confirma lo que dejó el agente con `CommitAll`, en el nodo: un commit de trabajo en curso.
2. En una tarea remota, `MarkPending` escribe `tasks.result_pending_since` antes de que la tarea pase a `awaiting_review`, de modo que una caída deja el resultado marcado para el reintento.
3. `Sync` se ejecuta en línea. Si no puede completarse, la finalización sigue siendo correcta, la marca se mantiene y el bucle de sincronización del resultado la completa después.

**Sincronización del resultado** (`application/node_result_sync.go`, `host/relay_result.go`)

1. `FetchBranch` descarga la rama de la tarea desde el nodo y la guarda como `refs/relay/<nodo>/<tarea>` (`NodeResultRef`, `ports/outbound/node_results.go`). El maestro comprueba el head recibido.
2. `Remove` se ejecuta con `WithConfirmedHead(head)`. El nodo borra el worktree y la rama solo mientras su rama siga apuntando a ese head.
3. El diff, el merge y el pin de la tarea se ejecutan después sobre la copia del maestro, a través del adaptador local. Hasta que la copia existe fallan con `ErrNodeNotReady`.
4. Un nodo sin conexión o una copia fallida dejan la tarea pendiente. `NodeResultSync.Execute` se vuelve a ejecutar en cada tick del bucle.

### Bucles en segundo plano

Ambos bucles arrancan desde `startLoops` en `internal/app/tasks_loops.go`:

- `runResultSyncLoop` ejecuta `NodeResultSync.Execute` cada 30 s (`background.ResultSyncTick`, `result_sync_loop.go`). La causa de un fallo se registra una vez y después se silencia durante 10 minutos (`resultSyncLogInterval`).
- `runNodeEventsLoop` ejecuta `background.RunNodeEvents` (`node_events_loop.go`). Lee los nodos habilitados cada 30 s (`NodeEventsTick`), mantiene un stream de eventos por nodo y vuelve a abrir un stream tras una espera que se duplica desde 1 s hasta 1 min (`NodeEventsBackoffMin` / `NodeEventsBackoffMax`). La espera se reinicia cuando un stream ha entregado un evento o ha estado abierto 30 s (`NodeEventsStableStream`).

### Persistencia

- `relay_nodes` (`20261224100000_create_relay_nodes.sql`): `id`, `name` y `address` (ambos `UNIQUE`), la `fingerprint` SHA-256 fijada, `enabled`, `created_at`. Un nodo deshabilitado permanece en la tabla y nunca se contacta.
- `tasks.node_id` (`20261224110000_add_task_node_id.sql`): `TEXT` anulable, `NULL` significa este PC. No tiene clave foránea a propósito: un nodo puede borrarse mientras una tarea en backlog aún lo nombra, y los casos de uso rechazan un nodo inexistente o deshabilitado.
- `tasks.result_pending_since` (`20261224120000_task_result_pending.sql`): marca de tiempo anulable de un resultado remoto que espera su copia en el maestro; `NULL` significa que no hay nada pendiente. Se limpia cuando la tarea sale de `awaiting_review` y cuando una finalización falla (`ResultSyncState`).
- Repositorios del maestro: `refs/relay/<nodo>/<tarea>` guarda la copia del resultado (`NodeResultRef`). Los pins de vida corta `refs/iwf-relay-bundle/*` mantienen alcanzable un commit base mientras se construye su bundle; los pins obsoletos se barren al construir el siguiente bundle.
- El nodo no tiene base de datos. Su estado es la carpeta `relay-cache/` y los worktrees de las tareas, ambos dentro de sus roots.

### Límites de seguridad

- **Fijación en ambos sentidos.** El nodo sirve TLS con `relayproto.ServerTLS`, que solo acepta el certificado del maestro cuya huella recibió (`--master-fingerprint`). El maestro conecta con `relayproto.ClientTLS` y solo acepta la huella del nodo guardada en `relay_nodes`. Una huella es el SHA-256 del DER del certificado (`relayproto.FingerprintOf`).
- **Roots permitidas.** Toda ruta que toca el nodo pasa por `Roots.Resolve` (`internal/irelay/roots.go`). Resuelve los enlaces simbólicos y falla con `ErrOutsideRoots` para cualquier cosa fuera de las roots. La caché, las subidas y los worktrees viven todos bajo una root.
- **Versión de protocolo 3.** `relayproto.ProtocolVersion` (`handshake.go`) se comprueba en el handshake. Una versión distinta se rechaza nombrando ambas versiones; los streams responden 426 con el mismo error.
- **Sin credenciales en el cable.** Los tipos del protocolo no llevan campos de credenciales. `internal/core/relayproto/no_credentials_test.go` recorre por reflexión cada struct exportado, y `tests/modules/tasks/relay_no_credentials_test.go` comprueba las peticiones que envía el maestro.
- **Redacción.** Los errores de refrescar un remoto (el refresco de la base antes de un bundle, `RefreshRemotes` y `refreshRemoteBase`) pasan por `redactRemoteText` (`git/redact.go`) antes de llegar a la UI o al log, así que una URL con credenciales nunca se muestra. Es una coincidencia por patrón, no una garantía: no cubre una `/` sin escapar dentro de una contraseña ni las URLs de estilo scp. El nodo no tiene un paso de redacción propio.
- **El nodo ejecuta lo que nombra el maestro.** Dentro de sus roots, una terminal ejecuta el programa que pida el maestro. La fijación por TLS mutuo es la única barrera, así que solo el maestro debería ser cliente de un nodo.

### Invariantes

- **El claim compara el nodo.** `ClaimTaskForStart` casa `node_id` con el nodo con el que se cargó la tarea, así que un cambio de nodo entre la carga y el claim hace fallar el claim.
- **Una finalización por tarea a la vez.** `FinishTask` rechaza una segunda finalización de una tarea mientras la primera está en vuelo (`inFlight`).
- **Un paso por tarea sobre el worktree del nodo.** Una sincronización del resultado, una reanudación, una nueva sesión y un reinicio por proyectos relacionados toman el mismo turno por tarea (`taskTurns`, `application/task_turn.go`), así que un barrido nunca borra el worktree de una tarea que se está reanudando. Antes de borrar nada, la sincronización vuelve a leer la tarea y la omite si ya no espera su resultado.
- **Borrado con head confirmado.** El nodo borra el worktree y la rama de una tarea solo cuando su head es el que confirmó el maestro.
- **Fallo cerrado antes de sincronizar.** El diff, el merge y el pin de una tarea remota se ejecutan solo sobre la copia sincronizada. Antes de que exista, devuelven `ErrNodeNotReady`, y no se fija ni se fusiona nada.
- **La marca antes del cambio de estado.** `result_pending_since` se escribe antes de `awaiting_review`, de modo que una caída deja el resultado para el reintento.

### Límites conocidos

- Cada transferencia de base es un bundle completo. `PrepareNodeBase` y `BundleBase` pueden omitir los commits que el nodo ya tiene, pero `start_task` no pasa ninguno, porque el maestro todavía no registra qué tiene cada nodo.
- Las tareas remotas solo se ejecutan en modo terminal (TUI). Un lanzamiento en chat se rechaza antes del claim.
- Los eventos publicados mientras el maestro está desconectado no se reproducen.
- El PTY es un único fichero, `internal/irelay/pty/session.go`, construido sobre `github.com/aymanbagabas/go-pty`, que el nodo usa en Linux, macOS y Windows; en este paquete no hay un backend separado por SO.

## 11. Configuración y carpeta de datos

La carpeta de datos la resuelve `config.DataDir`: primero `IWF_HOME`, después el fichero puntero que escribe la tarjeta de configuración y, por último, `~/.iworkflow` (`%USERPROFILE%\.iworkflow` en Windows). Todo lo siguiente se deriva de ella y no se puede cambiar por separado:

| Ruta | Contenido |
|---|---|
| `workspaces.db` | Base de datos SQLite |
| `worktrees/`, `attachments/`, `agents-files/`, `cursor-sessions/`, `agy-sessions/` | Worktrees de las tareas, imágenes de las tareas, biblioteca de `AGENTS.md`, ids de sesión de Cursor y de agy |
| `models/` | Modelo de voz (`make model`) |
| `tls/` | Certificado autofirmado, creado la primera vez (no se usa si se definen `IWF_TLS_CERT`/`IWF_TLS_KEY`) |
| `relay/` | El certificado del maestro que los nodos fijan: `relay-cert.pem` y `relay-key.pem`, creados en el primer arranque. La clave se queda en el maestro. Su huella se muestra en la tarjeta de nodos relay (sección 10) |
| `logs/` | `iworkflow.log`, rotado y comprimido con gzip |

Otras variables: las fuentes de la barra de uso (`IWF_CLAUDE_CREDENTIALS`, `IWF_CLAUDE_USAGE_URL`, `IWF_CODEX_SESSIONS_DIR`), `IWF_ENGRAM_URL`, los binarios de los agentes (`IWF_GENTLE_SHELL_BIN`, `IWF_PI_BIN`, `IWF_CLAUDE_BIN`, `IWF_CURSOR_BIN`, `IWF_AGY_BIN`), `IWF_GENTLE_PI_CONFIG_HOME`, TLS (`IWF_TLS`, `IWF_TLS_PORT`, `IWF_TLS_CERT`, `IWF_TLS_KEY`), el log (`IWF_LOG_LEVEL`, `IWF_LOG_MAX_MB`, `IWF_LOG_BACKUPS`), `IWORKFLOW_ADDR` e `IWF_SUPERVISED`. La tabla completa, con los valores por defecto, está en [docs/es/configuration.md](docs/es/configuration.md). En Windows, el instalador guarda una carpeta de datos personalizada como variable de usuario `IWF_HOME`.

Un nodo relay no tiene `IWF_HOME`. Su carpeta es `--data-dir` (variable `IRELAY_DATA_DIR`, por defecto `~/.irelay`) y contiene sus propios `relay-cert.pem` y `relay-key.pem`. Sus demás ajustes son flags con alternativas por variable de entorno: `--listen` (por defecto `:9443`), `--name`, `--root` (repetible, al menos uno, o `IRELAY_ROOTS` como lista de rutas), `--master-fingerprint`, `--max-bundle-bytes`, `--git-timeout`, `--transfer-timeout`, y `--version`, que imprime la versión del protocolo. La caché del nodo, `relay-cache/`, vive dentro de una root permitida y contiene los repositorios de caché, las subidas en curso, `agent-hooks/` y `agent-events/`. Los worktrees de las tareas también viven dentro de las roots, y el nodo no tiene base de datos. [docs/es/relay.md](docs/es/relay.md) explica la puesta en marcha.

### Mover la carpeta de datos

`internal/core/datahome` es dueño del puntero (`data-home`, una ruta absoluta en la carpeta de configuración del usuario, escrita de forma atómica; un puntero corrupto detiene el arranque en lugar de caer en una carpeta por defecto vacía) y del motor de movimiento. El módulo `data_home` solo pide el movimiento: `Mover.Request` valida el destino y escribe `move-pending.json` junto al puntero, y después el servidor se reinicia. El movimiento en sí se ejecuta en `internal/serverboot/movehome.go`, **antes de abrir el log y la base de datos**, para que nada escriba en la carpeta mientras se copia. Pasos: volcar el WAL de SQLite, listar la carpeta (sin seguir enlaces), copiar a `<destino>.iwf-moving` (fsync por fichero, con los enlaces absolutos hacia la carpeta antigua reescritos), verificar el árbol, reescribir `tasks.worktree_path` y `agents_files.path` en la base de datos copiada y compararla con la original (integridad y número de filas), renombrar la copia a su sitio, ejecutar `git worktree repair` por cada repositorio (si no, el siguiente `git worktree prune` olvidaría los worktrees movidos), escribir el puntero y borrar de la carpeta antigua solo lo que la nueva también contiene. Un fallo antes del cambio de puntero deja la carpeta antigua intacta (los enlaces de los worktrees vuelven a apuntar a ella y la copia se elimina); el resultado queda en `move-result.json` y se muestra en la tarjeta. Una caída en cualquier punto se reanuda en el siguiente arranque a partir de las marcas (`move-pending.json`, `.iwf-move-complete` en la copia y el puntero). El shell de escritorio trata las líneas `data folder move:` del log como señales de vida, así que una copia larga no agota su tiempo de arranque.

## 12. Tests

| Qué | Dónde | Cómo |
|---|---|---|
| Casos de uso | `*_test.go` junto al código | Table-driven, con puertos outbound simulados |
| Adaptadores SQL | `tests/modules/<feature>/` | SQLite temporal por test con las migraciones embebidas |
| Handlers y DTOs | junto al handler | `httptest`: DTO ↔ dominio, error de dominio → código HTTP y fragmento |
| Codecs de runtime | `runtime/*/` (+ `testdata/`) | Mapeo del protocolo con líneas grabadas y procesos falsos |
| JS del navegador | `web/static/js/` | `node --test` |
| UI | `end2end/` | Playwright contra el servidor Go (`make e2e`) |
| Lanzador de escritorio | `electron/test/` | `node --test` (`npm test` en `electron/`) |
| Modo relay | `tests/modules/relay/`, `tests/modules/tasks/relay_*_test.go`, `tests/modules/terminal/remote_*_test.go`, `tests/modules/project_tree/remote_task_test.go`, `internal/irelay/`, `internal/core/relayproto/` | Procesos reales y después tests unitarios (ver abajo) |

Cada feature mantiene los mocks de sus puertos en `mocks_test.go`. Los tests de Go se ejecutan con `-p 2` y, mientras se itera, de un módulo en uno.

### Tests del modo relay

| Qué | Dónde |
|---|---|
| Dos procesos reales | `tests/modules/relay/two_process_test.go` ejecuta el binario `irelay` (compilado una vez por `TestMain` en `helpers_test.go`) contra el maestro: fijación y rechazos, bundle hasta worktree, diff en vivo, terminal, sincronización del resultado con borrado confirmado, y reintento cuando el nodo vuelve |
| Tareas en un nodo | `tests/modules/tasks/relay_*_test.go` (arranque, diff en vivo, eventos, sincronización y recuperación del resultado, sin credenciales) |
| Terminales en un nodo | `tests/modules/terminal/remote_terminal_test.go`, `tests/modules/terminal/remote_agent_program_test.go` |
| Árbol de ficheros de una tarea en nodo | `tests/modules/project_tree/remote_task_test.go` |
| Unitarios de nodo y protocolo | `internal/irelay/...`, `internal/core/relayproto/...`, `cmd/irelay/...` |
| Tarjeta de ajustes y selector de nodo en el navegador | `end2end/go/relay_nodes.e2e.cjs`; `end2end/go/run_go.sh` compila `irelay` y define `IWF_E2E_IRELAY_BIN` |
| Sin credenciales | `internal/core/relayproto/no_credentials_test.go`, `tests/modules/tasks/relay_no_credentials_test.go` |

```bash
make irelay                                    # binario del nodo en bin/ (make irelay-cross: los targets de release)
go test -p 2 -count=1 ./internal/irelay/... ./internal/core/relayproto/... ./cmd/irelay/...
go test -p 2 -count=1 ./tests/modules/relay/...   # compila irelay por su cuenta; se omite sin la toolchain de go
go test -p 2 -count=1 ./tests/modules/tasks/... ./tests/modules/terminal/... ./tests/modules/project_tree/...
make e2e FILTER=relay_nodes
```

Las suites de dos procesos y de navegador solo se han ejecutado en Linux hasta ahora. Las compilaciones de macOS y Windows no las ejercitan.

## 13. Comandos y cómo añadir una feature

```bash
make generate     # templ + sqlc + tailwind (tras tocar .templ, SQL o CSS)
make dev          # servidor con el .env de la carpeta de trabajo, https://127.0.0.1:3000
make test         # go test -p 2 ./... más los tests de los scripts de empaquetado
make vet lint     # go vet y golangci-lint
make e2e          # suites Playwright (FILTER=<nombre> para elegir una)
make dist         # paquete de release en dist/;  make electron-build para el instalador
make irelay       # binario del nodo relay en bin/ (make irelay-cross: los targets de release)
```

Para añadir una feature:

1. Crea `internal/modules/<feature>/` con la estructura de la sección 3; mantén el dominio y la aplicación libres de `net/http`, `chi`, `templ`, `database/sql` y código generado.
2. Define los puertos outbound en el dominio, un caso de uso por acción y los adaptadores en `infrastructure`.
3. Conéctala en `infrastructure/di/<feature>_module.go` (`NewModule(deps)` + `Routes`) y añádela a `internal/app/app.go`.
4. Añade una migración (`Up` y `Down`) y sus consultas; ejecuta `make generate`.
5. Escribe los tests de la sección 12, incluido un test de Playwright para el caso de uso en el navegador.
6. Termina con `gofmt -l .` (vacío), `go vet ./...`, `golangci-lint run` y los tests de los paquetes tocados.
