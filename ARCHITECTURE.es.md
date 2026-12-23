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
10. [Configuración y carpeta de datos](#10-configuración-y-carpeta-de-datos)
11. [Tests](#11-tests)
12. [Comandos y cómo añadir una feature](#12-comandos-y-cómo-añadir-una-feature)

---

## 1. Visión general

iworkflow es una aplicación web autoalojada que lanza agentes de código con IA en paralelo. Cada tarea ejecuta un agente en su propio **git worktree**; el usuario revisa el diff y lo integra o lo descarta.

- **Backend:** Go, `net/http` + `chi`. Un único binario (`cmd/iworkflow`), sin CGO salvo el reconocedor de voz opcional (build tag `sherpa`).
- **UI:** renderizado en servidor con `templ`, interactividad con `htmx`, Tailwind CSS. JavaScript propio solo donde htmx no llega (terminal, editor, diffs, dock), siempre bajo `web/static/`.
- **Datos:** SQLite (`modernc.org/sqlite`, Go puro) con consultas generadas por `sqlc`; migraciones SQL al estilo `goose`, embebidas en el binario.
- **Tiempo real:** SSE para los eventos de las tareas y los refrescos, WebSocket para los terminales.
- **Escritorio:** `electron/` envuelve el mismo servidor en una ventana; es una carcasa, no una segunda implementación.

## 2. Estructura del repositorio

```text
cmd/iworkflow/          main, flags, listener HTTPS (secure.go), configuración del log
internal/
  app/                  composición de todos los módulos, router, shell, puentes entre módulos
  core/                 código transversal; nunca importa internal/modules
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

Los puertos outbound (interfaces) viven en `domain/ports/outbound/` y se implementan en `infrastructure`; los inbound solo existen cuando un caso de uso necesita un contrato explícito. Los módulos no se importan entre sí: lo que uno necesita de otro se expone con un puerto de dominio y se mapea en `internal/app` (ver `internal/app/bridges.go`). Todo método de I/O recibe `context.Context` como primer argumento, y el tiempo y los ids se inyectan.

## 4. Arranque y composition root

```mermaid
flowchart LR
  main["cmd/iworkflow/main.go"] --> env[".env + configuración del log"]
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
- **Puertos** (`domain/ports/outbound`): `TaskRepository`, `TaskGraphRepository`, `AgentRuntime`, `Worktree`, `AgentCatalog`, adjuntos, eventos, proyectos relacionados.
- **Casos de uso** (`application`): uno por fichero, p. ej. `create_task`, `finish_task`, `discard_task`, `add_task_dependency`, `get_task_graph`, `prune_merged_tasks`.
- **Inbound** (`infrastructure/adapters/inbound`): handlers por recurso (tablero, detalle, diff, formulario, compositor, ficheros, grafo, subagentes), `sse.go` para el stream en vivo y `dto/`.
- **Outbound** (`infrastructure/adapters/outbound`): `persistence` (sqlc), `git` (worktrees y merge), `runtime/{pi,claude,cursor,agy}`, `events`, `files`, `storage`, `probe`.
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
| Router | `runtime/agent_runtime_router.go` | Delega a través de una interfaz opcional. Un adaptador que no implementa `BtwRuntime` hace que `Ask` devuelva `ErrBtwUnsupported`; `AgentRuntime` no se amplía |
| `application.Btw` | `application/btw.go` | Gestor en memoria: un hilo por tarea, un turno en streaming a la vez, `Snapshot` devuelve copias. Cada bifurcación corre en una goroutine que posee; `Discard` la cancela y espera; `forget` hace lo mismo y además borra las preguntas guardadas (en `OnSessionDropped`: descartar, restablecer a pendientes, sesión nueva); `Close` se ejecuta al apagar (`CloseBtw`, antes de `StopAgents`). Un seguimiento lleva los últimos 6 turnos respondidos, con respuestas recortadas a 2000 runas |
| Handlers | `inbound/btw_handlers.go` | `POST /tasks/{id}/btw` (campo `message`) pregunta y responde con el hilo; `GET` responde con el hilo, o con el placeholder vacío; `DELETE` lo descarta. Los rechazos son 400 (pregunta no válida), 404 (no existe la tarea), 409 (sin capacidad, tarea no ejecutable, ocupado) o 500 (inesperado, registrado, con texto genérico) |
| Capacidad | `models.AgentCapabilities.Btw` | Solo la fija el adaptador de claude. Sin ella, el composer no ofrece el modo btw (`CanBtw`). El composer no tiene botón btw: Alt+B y un `/btw ` al principio entran en el modo |
| Almacén | `persistence/task_btw_question_repository.go`, migración `20261222100000_create_task_btw_questions.sql` | Tabla `task_btw_questions`: una fila por pregunta, escrita al preguntar (en streaming) y cerrada una vez con su respuesta o su fallo. Las filas se borran en cascada con su tarea, y descartar, restablecer a pendientes o empezar una sesión nueva las borra (`DeleteByTask`, mediante `forget`). Al arrancar, las filas que un reinicio dejó en streaming pasan a fallidas (`ReconcileInterrupted`) |
| Lista y respuestas | `inbound/btw_questions_handlers.go`, `presentation/components/btw_questions.templ` | Pestañas del panel `/tasks/{id}/questions` (una tarjeta por pregunta) y `/tasks/{id}/questions/{qid}` (la respuesta). La caja de preguntas envía `POST /tasks/{id}/questions-ask`; la entrada btw de las acciones es `GET /tasks/{id}/btw-entry`. Una pregunta aceptada por cualquiera de las dos vías responde `HX-Trigger: btw-questions-changed`, que refresca la lista y la entrada |

El hilo lo dibuja `BtwSlot`, hermano del contenedor de la transcripción y no hijo de él: la transcripción se refresca con morph en cada actividad y lo eliminaría. Mientras un turno se escribe, el hilo consulta `GET` cada 600 ms (`hx-sync="this:replace"`, `hx-swap="morph:outerHTML"`). `web/static/js/btw.js` mantiene el estado de desplegado y la selección de texto a través de cada morph, y gestiona teclas, copia y el paso de una respuesta al composer; las preguntas, las respuestas y los descartes son siempre peticiones al servidor. La página de detalle restaura el hilo desde `Snapshot` al recargar.

La lista y sus respuestas se leen del almacén, no del hilo: `Btw.Questions` las lista de la más reciente a la más antigua y `Btw.Question` lee una (una pregunta de otra tarea no se encuentra). La pestaña de la respuesta lee el texto en vivo de su turno mientras el hilo lo tiene, porque el almacén guarda la respuesta solo cuando termina. La lista y la entrada se refrescan con el stream de la tarea y con `btw-questions-changed`; solo consultan cada 600 ms mientras una respuesta se escribe.

## 6. Runtimes de agente

Todo runtime implementa el puerto `AgentRuntime` y declara sus capacidades con honestidad (diálogos, reanudar, selección de modelo, niveles de razonamiento, steer, follow-up, subagentes, preguntas laterales btw). `runtime/agent_runtime_router.go` elige el adaptador por id de runtime; `runtime/agent_process.go` reúne lo que comparten los agentes que son procesos hijo (shell de login con `exec`, entorno limpio, límites de recursos, parada supervisada).

| Runtime | Binario | Protocolo | Notas |
|---|---|---|---|
| `gentle-shell`, `pi` | `IWF_GENTLE_SHELL_BIN`, `IWF_PI_BIN` | RPC JSONL (`runtime/pi`) | Capacidades completas, incluidos steer, follow-up y la actividad de subagentes (widget `gentle-agents`). |
| `claude` | `IWF_CLAUDE_BIN` | `claude -p` stream-json por stdio (`runtime/claude`) | Las peticiones de permiso se convierten en diálogos; se lanza con `acceptEdits`; lee el `AGENTS.md` del worktree. Modelos: alias estáticos. Es el único runtime con preguntas laterales btw (sección 5). |
| `cursor` | `IWF_CURSOR_BIN` | ACP, JSON-RPC 2.0 (`runtime/cursor`) | El id de sesión de cada tarea se guarda en `$IWF_HOME/cursor-sessions/<tarea>` para reanudar con `session/load`; la lista de modelos la da el propio agente. |
| `agy` | `IWF_AGY_BIN` | ACP, JSON-RPC 2.0 (`runtime/agy`) | El id de sesión de cada tarea se guarda en `$IWF_HOME/agy-sessions/<tarea>` para reanudar con `session/load`; la lista de modelos la da el propio agente por ACP. Admite niveles de razonamiento (*thinking*). |

Cada codec traduce entre el formato de cable del runtime y los tipos de dominio `AgentCommand` / `AgentEvent`, de modo que los casos de uso y la UI no conocen el protocolo.

**Añadir un agente:** implementa `AgentRuntime` en `runtime/<agente>/`, regístralo en el router con su id de runtime, añade la variante a `AgentRuntime` en `agent_settings` (y a su binario o catálogo de modelos), y pruébalo con un proceso falso (`tests/fixtures/`) más tests de mapeo del protocolo. El dominio, los casos de uso y la UI no cambian.

## 7. Persistencia

- Fichero SQLite `$IWF_HOME/workspaces.db`, abierto por `internal/core/db` en modo WAL con timeout de bloqueo. Las migraciones son ficheros SQL en `internal/core/db/migrations/`, embebidos y aplicados al arrancar (`-- +goose Up` / `Down`); `goose redo` debe funcionar con cada una nueva.
- Cada módulo es dueño de su acceso al esquema: las consultas están en `persistence/queries/*.sql`, `persistence/sqlc.yaml` configura `sqlc` y el código generado va a `persistence/gen/`. Los repositorios mapean filas a modelos de dominio; los tipos generados no salen del paquete. Nunca se construye SQL concatenando cadenas.
- Lo que no pertenece a la base de datos vive en la carpeta de datos: worktrees de las tareas, adjuntos, biblioteca de `AGENTS.md`, ids de sesión de Cursor y el modelo de voz.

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
| `terminal` | Terminales PTY (`creack/pty`) por WebSocket. |
| `agent_settings` | Runtime, modelo, razonamiento y límites por workspace. |
| `agents_files` | Biblioteca de `AGENTS.md` e instalación en un workspace. |
| `project_tree` | Árbol de ficheros, editor, estado, stage y commit de git de un proyecto. |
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

| Paquete de `internal/core` | Función |
|---|---|
| `config`, `env` | Configuración del proceso (`.env`, `IWF_*`) y entorno de los procesos hijo. |
| `db`, `logfile`, `logx` | SQLite y migraciones; log rotado por tamaño; utilidades de `slog`. |
| `web`, `components`, `site`, `browser` | Contrato `Module`, middlewares, componentes templ compartidos, recursos estáticos y contrato con el navegador. |
| `listen`, `tlsx`, `launch`, `restart` | Dirección de escucha, TLS, flags y apertura del navegador, reinicio supervisado. |
| `gitx`, `process`, `linediff` | Ejecutor de la CLI de git, parada de árboles de procesos, marcas de cambio por línea. |
| `datahome`, `sidechannel` | Puntero de la carpeta de datos y motor de movimiento (sección 10); traducción de los hooks de un agente a eventos de ciclo de vida neutros para el modo Terminal (`claude_hook.go`), compartida por el comando oculto de hooks y el runtime de terminal. |
| `dock`, `i18n`, `markdown`, `urlpath`, `refresh`, `notify` | Shell del workspace, idiomas, Markdown seguro, rutas en URL, avisos de cambio. |

## 10. Configuración y carpeta de datos

La carpeta de datos la resuelve `config.DataDir`: primero `IWF_HOME`, después el fichero puntero que escribe la tarjeta de configuración y, por último, `~/.iworkflow` (`%USERPROFILE%\.iworkflow` en Windows). Todo lo siguiente se deriva de ella y no se puede cambiar por separado:

| Ruta | Contenido |
|---|---|
| `workspaces.db` | Base de datos SQLite |
| `worktrees/`, `attachments/`, `agents-files/`, `cursor-sessions/`, `agy-sessions/` | Worktrees de las tareas, imágenes de las tareas, biblioteca de `AGENTS.md`, ids de sesión de Cursor y de agy |
| `models/` | Modelo de voz (`make model`) |
| `tls/` | Certificado autofirmado, creado la primera vez (no se usa si se definen `IWF_TLS_CERT`/`IWF_TLS_KEY`) |
| `logs/` | `iworkflow.log`, rotado y comprimido con gzip |

Otras variables: las fuentes de la barra de uso (`IWF_CLAUDE_CREDENTIALS`, `IWF_CLAUDE_USAGE_URL`, `IWF_CODEX_SESSIONS_DIR`), `IWF_ENGRAM_URL`, los binarios de los agentes (`IWF_GENTLE_SHELL_BIN`, `IWF_PI_BIN`, `IWF_CLAUDE_BIN`, `IWF_CURSOR_BIN`, `IWF_AGY_BIN`), `IWF_GENTLE_PI_CONFIG_HOME`, TLS (`IWF_TLS`, `IWF_TLS_PORT`, `IWF_TLS_CERT`, `IWF_TLS_KEY`), el log (`IWF_LOG_LEVEL`, `IWF_LOG_MAX_MB`, `IWF_LOG_BACKUPS`), `IWORKFLOW_ADDR` e `IWF_SUPERVISED`. La tabla completa, con los valores por defecto, está en [docs/es/configuration.md](docs/es/configuration.md). En Windows, el instalador guarda una carpeta de datos personalizada como variable de usuario `IWF_HOME`.

### Mover la carpeta de datos

`internal/core/datahome` es dueño del puntero (`data-home`, una ruta absoluta en la carpeta de configuración del usuario, escrita de forma atómica; un puntero corrupto detiene el arranque en lugar de caer en una carpeta por defecto vacía) y del motor de movimiento. El módulo `data_home` solo pide el movimiento: `Mover.Request` valida el destino y escribe `move-pending.json` junto al puntero, y después el servidor se reinicia. El movimiento en sí se ejecuta en `cmd/iworkflow/movehome.go`, **antes de abrir el log y la base de datos**, para que nada escriba en la carpeta mientras se copia. Pasos: volcar el WAL de SQLite, listar la carpeta (sin seguir enlaces), copiar a `<destino>.iwf-moving` (fsync por fichero, con los enlaces absolutos hacia la carpeta antigua reescritos), verificar el árbol, reescribir `tasks.worktree_path` y `agents_files.path` en la base de datos copiada y compararla con la original (integridad y número de filas), renombrar la copia a su sitio, ejecutar `git worktree repair` por cada repositorio (si no, el siguiente `git worktree prune` olvidaría los worktrees movidos), escribir el puntero y borrar de la carpeta antigua solo lo que la nueva también contiene. Un fallo antes del cambio de puntero deja la carpeta antigua intacta (los enlaces de los worktrees vuelven a apuntar a ella y la copia se elimina); el resultado queda en `move-result.json` y se muestra en la tarjeta. Una caída en cualquier punto se reanuda en el siguiente arranque a partir de las marcas (`move-pending.json`, `.iwf-move-complete` en la copia y el puntero). El shell de escritorio trata las líneas `data folder move:` del log como señales de vida, así que una copia larga no agota su tiempo de arranque.

## 11. Tests

| Qué | Dónde | Cómo |
|---|---|---|
| Casos de uso | `*_test.go` junto al código | Table-driven, con puertos outbound simulados |
| Adaptadores SQL | `tests/modules/<feature>/` | SQLite temporal por test con las migraciones embebidas |
| Handlers y DTOs | junto al handler | `httptest`: DTO ↔ dominio, error de dominio → código HTTP y fragmento |
| Codecs de runtime | `runtime/*/` (+ `testdata/`) | Mapeo del protocolo con líneas grabadas y procesos falsos |
| JS del navegador | `web/static/js/` | `node --test` |
| UI | `end2end/` | Playwright contra el servidor Go (`make e2e`) |
| Lanzador de escritorio | `electron/test/` | `node --test` (`npm test` en `electron/`) |

Cada feature mantiene los mocks de sus puertos en `mocks_test.go`. Los tests de Go se ejecutan con `-p 2` y, mientras se itera, de un módulo en uno.

## 12. Comandos y cómo añadir una feature

```bash
make generate     # templ + sqlc + tailwind (tras tocar .templ, SQL o CSS)
make dev          # servidor con el .env de la carpeta de trabajo, https://127.0.0.1:3000
make test         # go test -p 2 ./... más los tests de los scripts de empaquetado
make vet lint     # go vet y golangci-lint
make e2e          # suites Playwright (FILTER=<nombre> para elegir una)
make dist         # paquete de release en dist/;  make electron-build para el instalador
```

Para añadir una feature:

1. Crea `internal/modules/<feature>/` con la estructura de la sección 3; mantén el dominio y la aplicación libres de `net/http`, `chi`, `templ`, `database/sql` y código generado.
2. Define los puertos outbound en el dominio, un caso de uso por acción y los adaptadores en `infrastructure`.
3. Conéctala en `infrastructure/di/<feature>_module.go` (`NewModule(deps)` + `Routes`) y añádela a `internal/app/app.go`.
4. Añade una migración (`Up` y `Down`) y sus consultas; ejecuta `make generate`.
5. Escribe los tests de la sección 11, incluido un test de Playwright para el caso de uso en el navegador.
6. Termina con `gofmt -l .` (vacío), `go vet ./...`, `golangci-lint run` y los tests de los paquetes tocados.
