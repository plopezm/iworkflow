# Configuración

> 🇬🇧 [English version](../configuration.md) · [← README](../../README.es.md)

## Variables de entorno

Variables de entorno (se admite `.env`, ver `.env.example`):

| Variable | Por defecto |
|---|---|
| `IWF_HOME` | `~/.iworkflow`. Carpeta de datos; todo lo siguiente se deriva de ella y no se puede cambiar por separado: `workspaces.db` (SQLite, migraciones automáticas), `worktrees/`, `attachments/` (imágenes adjuntas a las tareas; se borran cuando la tarea termina), `agents-files/` (biblioteca de `AGENTS.md`), `cursor-sessions/` y `agy-sessions/` (id de sesión ACP de cada tarea, para reanudarla), `models/` (modelo de voz del dictado; `make model` lo descarga), `bots/` (un fichero de memoria por [bot](bots.md#memoria)), `searxng/` (la instancia de búsqueda gestionada, ver [Lecturas web](bots.md#lecturas-web)), `tls/`, `relay/` (el certificado del maestro que fijan los nodos relay, ver [Modo relay](relay.md)) y `logs/` |
| `IWF_GENTLE_SHELL_BIN` | `gentle-shell` (se lanza como `--mode rpc` con `GENTLE_SHELL_INTERACTIVE_HOST=1`) |
| `IWF_PI_BIN` | `pi` (runtime `pi`, se lanza como `--mode rpc`) |
| `PI_CODING_AGENT_DIR` | `~/.pi/agent`. La carpeta del agente de pi. Las bifurcaciones [btw](btw.md) de `pi` y `gentle-shell` leen de su carpeta `npm` la extensión de un proveedor empaquetado |
| `IWF_PI_BTW_EXTENSIONS` | Vacío. Extensiones que cargan las bifurcaciones [btw](btw.md) de `pi` y `gentle-shell`, separadas como en `PATH`. Solo rutas absolutas: una relativa detiene el arranque (`IWF_PI_BTW_EXTENSIONS must hold absolute paths`), porque se resolvería dentro del worktree. Sustituye la extensión del proveedor de la sesión que se busca si no en la carpeta del agente |
| `IWF_CLAUDE_BIN` | `claude` (runtime `claude`: Claude Code con `-p` y el protocolo stream-json; se elige en el selector de runtime del menú lateral; acepta ediciones de ficheros, pide confirmación para el resto y lee el `AGENTS.md` del proyecto). El proveedor Claude Code de los [bots](bots.md#proveedores) no lee esta variable: ejecuta `claude` desde el `PATH` |
| `IWF_CURSOR_BIN` | `agent` (runtime `cursor`: Cursor CLI en modo servidor ACP, `agent acp`; requiere haber iniciado sesión con `agent login`) |
| `IWF_AGY_BIN` | `agy` (runtime `agy`: Antigravity CLI en modo servidor ACP, `agy acp`) |
| `IWF_CODEX_BIN` | `codex` (runtime `codex`: la TUI propia de Codex CLI en el terminal de la tarea; también la lista de modelos (`codex debug models`) y el inicio de sesión de la tarjeta del agente, `codex login`) |
| `IWF_GENTLE_PI_CONFIG_HOME` | `~/.pi/gentle-ai` (contiene `profiles.json` y `models.json`) |
| `IWF_TLS` | sin definir o `auto`: HTTPS está siempre activo, con un certificado autofirmado que se crea en `tls/` dentro de la carpeta de datos y se reutiliza (ver [HTTPS](#https)). `off` sirve HTTP plano; solo para tests y CI, registra un aviso. Cualquier otro valor es un error |
| `IWF_TLS_PORT` | sin definir: el puerto de escucha habitual. Cambia el puerto de escucha (1024–65535); HTTPS se sirve ahí, p. ej. `9000` → `https://host:9000` |
| `IWF_TLS_CERT` / `IWF_TLS_KEY` | Ficheros PEM de tu propio certificado y de su clave, que se usan en lugar del autofirmado; define los dos o ninguno |
| `IWF_ENGRAM_URL` | sin definir: desactivado. URL base de la API HTTP local de Engram, por ejemplo `http://127.0.0.1:7437`. Si se define con una URL http o https válida, activa la memoria de Engram de cada workspace (ver [Memoria de Engram](integrations.md#memoria-de-engram)). Un valor no válido la deja desactivada y registra un aviso al arrancar |
| `IWF_SEARXNG` | sin definir: activada. `off` (en cualquier forma) desactiva la SearXNG gestionada que sirve la búsqueda web de los [bots](bots.md#lecturas-web) mientras no haya proveedor guardado: no se descarga, instala ni arranca nada, y la pestaña Búsqueda web la muestra como desactivada. Cualquier otro valor la deja activada |
| `IWF_CLAUDE_CREDENTIALS` | `~/.claude/.credentials.json`. Credenciales OAuth de Claude Code, que lee la [barra de uso](workspace.md#límites-de-uso) |
| `IWF_CLAUDE_USAGE_URL` | sin definir: el endpoint real de uso de Anthropic. Sustituye al endpoint de uso de la suscripción de Claude |
| `IWF_CODEX_SESSIONS_DIR` | `~/.codex/sessions`. Donde Codex escribe sus ficheros de sesión; se leen para los límites de Codex |
| `IWF_CODEX_STATUS_HOOKS` | sin definir: activados. `off` (en cualquier forma) impide que iWorkflow escriba los hooks de estado de Codex en `config.toml` (en `CODEX_HOME`, o `~/.codex`) y quita el bloque que escribió en el siguiente lanzamiento, así que Codex no ejecuta ninguno. Cualquier otro valor los deja activados. Ver la nota de hooks de estado de Codex en la fila de codex |


## Carpeta de datos

Para mover la carpeta de datos: abre **Configuración → Recursos**, escribe la nueva carpeta absoluta en la tarjeta **Carpeta de datos** y pulsa *Mover carpeta*. El servidor se reinicia, copia todo (base de datos, worktrees, adjuntos, modelos…), comprueba la copia, reescribe las rutas guardadas y los worktrees de git, cambia a la carpeta nueva y solo entonces borra la antigua. Se niega mientras una tarea se está iniciando, ejecutando o finalizando (ojo: Claude y pi retoman la conversación por carpeta, así que las tareas que ya se iniciaron empiezan una conversación nueva tras el movimiento; las de Cursor y agy conservan la suya), y también si la carpeta nueva no está vacía, no se puede escribir, está anidada con la antigua o no tiene espacio suficiente. Si algo falla, la carpeta antigua queda intacta y en uso, y la tarjeta explica el motivo. La elección se guarda en un fichero puntero de una sola línea en la carpeta de configuración del usuario (`~/.config/iworkflow/data-home` en Linux, `~/Library/Application Support/iworkflow/data-home` en macOS, `%APPDATA%\iworkflow\data-home` en Windows), fuera de la carpeta de datos, así que las actualizaciones y las reinstalaciones lo conservan. `IWF_HOME` (entorno o `.env`) tiene prioridad sobre el puntero; mientras esté definida, la tarjeta es de solo lectura. También puedes definir `IWF_HOME` tú mismo (en Windows, el instalador lo pregunta y lo guarda como variable de entorno de usuario) tras copiar allí el antiguo `~/.iworkflow`. En Windows, la carpeta personal se toma de `USERPROFILE` cuando falta `HOME`.

Además de la base de datos, los worktrees y los adjuntos, la carpeta contiene `summaries/` con los [resúmenes de trabajo](summaries.md) generados en Markdown.

## Logs

El servidor escribe en stderr y, a la vez, en `$IWF_HOME/logs/iworkflow.log` (por defecto `~/.iworkflow/logs/iworkflow.log`). La ubicación del fichero es fija; estas variables lo ajustan:

| Variable | Por defecto | Efecto |
|---|---|---|
| `IWF_LOG_LEVEL` | `info` | `debug` registra también cada petición HTTP y más detalle; cualquier otro valor deja `info`. |
| `IWF_LOG_MAX_MB` | `10` | Tamaño en MB a partir del cual se rota el fichero de log. Un valor menor que 1 o no numérico vuelve al valor por defecto. |
| `IWF_LOG_BACKUPS` | `5` | Ficheros rotados que se conservan, comprimidos con gzip; los más antiguos se borran. Misma regla para los valores no válidos. |

La línea de arranque con el enlace de acceso contiene el token: trata el log como información sensible.

## Dictado por voz

El campo Prompt de los formularios de crear y editar tarea tiene un botón de micrófono. Grabas, escuchas la grabación y la confirmas; el servidor la transcribe con [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx) y el modelo Qwen3-ASR 0.6B, y el texto se añade al prompt como un párrafo nuevo. El navegador necesita un origen seguro (HTTPS o `localhost`) para abrir el micrófono, y las grabaciones se limitan a 60 segundos.

1. `make model` descarga el modelo ya convertido (unos 840 MB) en `$IWF_HOME/models/` (por defecto `~/.iworkflow/models/`) y lo verifica con las sumas sha256 fijadas en `asr-model.sha256`.
2. El reconocedor de voz es el único código cgo del proyecto, tras el build tag `sherpa`. `make build`, `make dev` y `make dist` lo activan (`GO_TAGS=sherpa`); `make build GO_TAGS=` genera un binario sin CGO, en el que el dictado responde "no disponible". `make dist` copia además las librerías compartidas de sherpa-onnx del sistema actual junto al binario (`lib/` en Linux y macOS, la misma carpeta en Windows). Solo se transcribe una grabación a la vez; una segunda petición recibe `429` y el usuario la reintenta.

## HTTPS

El servidor sirve solo HTTPS, en su puerto de escucha (por ejemplo `https://127.0.0.1:9000`). Está siempre activo. Los navegadores solo exponen el micrófono (dictado por voz) en un contexto seguro, así que el micrófono funciona también desde otros dispositivos una vez que su navegador acepta el certificado.

```bash
make dev                       # https://127.0.0.1:3000
make run                       # igual, tras make dist
```

Sin `IWF_TLS_CERT` ni `IWF_TLS_KEY`, el servidor crea la primera vez un certificado autofirmado en `$IWF_HOME/tls/`, válido para `localhost`, `127.0.0.1` y la IP de red de la máquina. Se reutiliza hasta que le queden 30 días o cambie la IP, y entonces se recrea en el siguiente arranque. El navegador avisa de un certificado no fiable la primera vez: acéptalo una vez por dispositivo.

`IWF_TLS=off` sirve HTTP plano en su lugar. Es solo para tests y CI; el servidor registra un aviso al arrancar así.

`IWF_TLS_PORT` cambia el puerto de escucha (1024–65535). Hay un único listener: HTTPS se sirve en ese puerto (`9000` → `https://host:9000`). **Configuración → Acceso desde la red** muestra el enlace y el QR de HTTPS. `--addr` / `IWORKFLOW_ADDR` fijan la dirección de escucha.

## Modo de agente por defecto

**Configuración → General → Terminal → Modo agente por defecto** elige cómo muestran su agente las tareas nuevas: *Chat* (por defecto; mejor en el móvil) o *Terminal*, que ejecuta la TUI del propio agente en una sesión de terminal de la tarea. La primera vez que se abre la aplicación lo pregunta una sola vez, con una imagen de cada modo; la respuesta se guarda en SQLite y se puede cambiar aquí después. El modo Terminal funciona con pi, gentle-shell y Claude; los eventos de ciclo de vida (en ejecución, terminado, necesita atención) llegan a la página de la tarea por un canal lateral privado.

El modo Terminal sigue las mismas reglas que el chat donde puede: una tarea en modo terminal no tiene «Sesión nueva» (un lanzamiento nuevo necesita un primer prompt y la vista de terminal no tiene caja de mensaje), los proyectos relacionados se entregan al agente (Claude recibe además `--add-dir` y las reglas de solo lectura) y los límites de memoria y CPU de **Configuración → Recursos** se aplican en Linux con systemd. Un primer prompt que empieza por `@` o es igual a un comando de `claude` se envía con un espacio delante para que el agente lo lea como mensaje. Las imágenes adjuntas al primer prompt se escriben en ficheros privados y sus rutas se añaden al prompt para que el agente las lea; los ficheros se borran cuando el agente termina. Las notificaciones de Claude (por ejemplo «esperando tu respuesta») aparecen como avisos emergentes en todas las páginas abiertas, con el título de la tarea delante; una repetición del mismo aviso en pocos segundos se muestra una sola vez.

Límites conocidos del modo Terminal (decisiones de alcance, no fallos):

- pi no emite ningún evento de notificación, así que no muestra avisos.
- En Windows el job object que mata los procesos sobrantes se crea después de arrancar el shell; un proceso lanzado en ese instante queda fuera.

## Runtimes de agente

El selector de runtime del menú lateral admite `gentle-shell`, `pi`, `claude`, `cursor`, `agy` y `codex`. La elección se fija al arrancar cada tarea.

No hay agente por defecto. La primera vez que se abre la app pregunta una sola vez, en este orden: idioma, agente (de la lista de agentes encontrados en esta máquina) y modo de agente. La elección se guarda en SQLite y se puede cambiar después en el selector de runtime; mientras no haya agente elegido, las tareas no arrancan y lo indican. Si el agente que pide una tarea (el que elegiste) no está instalado, la tarea arranca con el primero instalado, en el orden anterior, sin preguntar; el modelo y el nivel de thinking elegidos para el agente que falta no se trasladan. Si no hay ninguno instalado, la tarea falla con un mensaje que indica la variable `IWF_*_BIN` que hay que definir. Cuando un agente termina con error, la tarea muestra su código de salida y las últimas líneas que escribió en stderr.

| Runtime | Binario | Capacidades |
|---|---|---|
| `gentle-shell` / `pi` | `IWF_GENTLE_SHELL_BIN` / `IWF_PI_BIN` | todas (steer, follow-up, diálogos, reanudar, modelo, thinking, subagentes) y preguntas laterales [btw](btw.md) y sus seguimientos (solo lectura, bifurcación de la sesión) |
| `claude` | `IWF_CLAUDE_BIN` | diálogos, reanudar, modelo, thinking y preguntas laterales [btw](btw.md) y sus seguimientos (solo lectura) |
| `cursor` | `IWF_CURSOR_BIN` | diálogos, reanudar y modelo (la lista de modelos se obtiene del propio agente por ACP). Las ediciones de ficheros se aceptan; el resto pide confirmación |
| `agy` | `IWF_AGY_BIN` | diálogos, reanudar, modelo (obtenido por ACP) y thinking. Las ediciones de ficheros se aceptan; el resto pide confirmación |
| `codex` | `IWF_CODEX_BIN` | chat: diálogos, reanudar, modelo y pensamiento (los niveles de esfuerzo que `codex debug models` indica para cada modelo), a través de `codex app-server` por stdio. Cada tarea tiene su propio proceso y guarda su hilo para reanudar; los permisos de comandos y de cambios de archivos se preguntan como diálogos (el de cambios de archivos lista los archivos que escribe) y nada se acepta por sí solo; las peticiones que codex envía y iworkflow no atiende se rechazan con un aviso; detener interrumpe el turno en curso. Las peticiones de permisos abren un diálogo que muestra los permisos que concedería, concedidos solo para el turno y tal como se muestran; una pregunta del usuario con opciones, o una pregunta de texto libre, abre un diálogo; una petición cuyo contenido no se puede mostrar completo (demasiados archivos, un campo desconocido, varias preguntas, un secreto) se rechaza con un aviso, y nunca se aprueba con parte oculta. Un turno que codex no logra empezar termina el agente, para que se pueda volver a lanzar. Modo terminal: la TUI de Codex con su modelo y su esfuerzo, reanudar (`codex resume --last`) y carpetas relacionadas (`--add-dir`). Btw: una pregunta lateral bifurca el hilo del chat a través de `codex app-server` (`thread/fork`, efímero, de solo lectura, permisos rechazados, hooks y funcionalidades de herramientas listadas en `runtime/codex/btw_runtime.go` desactivadas). **Servidores MCP de la bifurcación:** cada servidor MCP de los ficheros de configuración que carga la bifurcación queda desactivado para ella (`-c mcp_servers={"<nombre>"={enabled=false}}`, una entrada por servidor, así que ninguno arranca allí). Los ficheros son el `config.toml` de la carpeta de codex que obtiene la bifurcación (`~/.codex`, porque la bifurcación no recibe el `CODEX_HOME` del host), `/etc/codex/config.toml`, y el `.codex/config.toml` de cada carpeta de proyecto que codex carga para la tarea: desde la raíz del proyecto (la carpeta más cercana con un `.git`) hasta la carpeta de la tarea, y solo donde el proyecto sea de confianza en ese config (`[projects."<ruta>"] trust_level = "trusted"`; una carpeta sin entrada sigue a la carpeta de encima). La pregunta se rechaza, con el motivo y sin lanzar la bifurcación, cuando uno de esos ficheros existe pero no se puede leer o no parsea como TOML, cuando su `mcp_servers` no es una tabla, o cuando un nombre de servidor tiene un carácter de control, que el override no puede escribir. Las tareas de chat y de terminal no cambian. **No verificado:** una bifurcación real con un turno (no se hizo ninguna llamada al modelo); codex 0.180.0 desactivó todos los servidores en el override y no arrancó ninguno en `thread/start`, mientras que la misma config sí arrancaba su servidor sin el override. `/etc/codex/config.toml` se lee porque la CLI nombra esa ruta, pero no se probó en un sistema real. **Hooks de estado (modo terminal).** En cada lanzamiento de codex en terminal, iworkflow se asegura de que la config de codex (`config.toml` en `CODEX_HOME`, o `~/.codex`) tenga un bloque entre las marcas `# >>> iworkflow codex status hooks >>>` y `# <<< ... <<<`. El bloque añade un hook para `UserPromptSubmit`, `Stop`, `PermissionRequest` y `PostToolUse`, cada uno ejecutando el binario de iworkflow, así que la tarea muestra en ejecución, terminado y necesita atención. El bloque va al final del fichero; tus propios ajustes y hooks se conservan byte a byte, y un bloque ya presente se deja como está. La config debe parsear como TOML: una config que no lo haga, o una escritura que cambiaría cualquier valor aparte de los grupos de hooks de iworkflow, se rechaza y no se escribe nada. Las líneas que codex escribe entre los marcadores (su propio estado de hooks, por ejemplo) se conservan al reescribir o quitar el bloque. **Aprobación, una vez:** codex ejecuta un hook solo después de que lo apruebes en su propia revisión de hooks, que muestra los hooks de tu config. Apruébalos ahí una vez; siguen aprobados mientras el bloque no cambie. Hasta entonces la tarea funciona con normalidad, sin eventos de estado. Si cambia la ruta del binario de iworkflow, el hook cambia y codex vuelve a pedir la aprobación. **Desactivarlo:** `IWF_CODEX_STATUS_HOOKS=off` no escribe el bloque y quita el que escribió iworkflow en el siguiente lanzamiento; borrar solo el bloque se deshace en el siguiente lanzamiento, salvo que lo desactives. Un bloque cuyas marcas se perdieron se reconoce por sus propios grupos de hooks y se reescribe una vez. Un nodo de relay anterior al hook de codex ejecuta codex sin él y registra un aviso. **Quitarlo:** borra el bloque entre las marcas (o el fichero, si no tiene nada más). Las sesiones de codex fuera de iworkflow ejecutan los hooks sin hacer nada, porque no hay fichero de eventos en su entorno. Un nodo de relay ejecuta solo el modo terminal (un lanzamiento en chat allí se rechaza, como para todo agente): el lanzamiento de codex en un nodo de relay ejecuta `codex` desde el `PATH` del nodo |

Claude Code y Codex muestran su sesión de CLI en la tarjeta del agente (Configuración > Terminal): si está conectada, y el mismo control de inicio de sesión que los [proveedores de bots](bots.md#providers). El inicio de sesión ejecuta la CLI oficial (`claude auth login`, `codex login`) en esta máquina; iworkflow nunca lee ni guarda sus credenciales, y el inicio de sesión y los proveedores de bots comparten una sola sesión por CLI.

## Argumentos del ejecutable

Al arrancar, `iworkflow` abre la interfaz web en el navegador (`https://<host>:<puerto>` del servidor; si escucha en `0.0.0.0`, se usa `127.0.0.1`). `iworkflow-server` ([sin interfaz](production.md#servidor-sin-interfaz)) acepta los mismos argumentos y nunca abre un navegador; `--no-open` se acepta y no cambia nada.

| Argumento | Efecto |
|---|---|
| `--no-open` | Arranca solo el servidor, sin abrir el navegador. |
| `--addr HOST:PORT` | Dirección de escucha (también la variable `IWORKFLOW_ADDR`). La fija: se ignoran los ajustes de red guardados. Por defecto `127.0.0.1:3000` (`:9000` cuando está empaquetado). |
| `--site-root DIR` | Carpeta con los recursos estáticos. Por defecto, `site/` junto al ejecutable; si no existe, `web/static`. |
| `-h`, `--help` | Muestra la ayuda. |

Ejemplos: `./iworkflow --no-open`, `make run ARGS=--no-open`, `make dev ARGS=--no-open`.

En desarrollo (`make dev`), el servidor escucha solo en `127.0.0.1`.

## Acceso desde otros dispositivos

Por defecto, el servidor escucha solo en `127.0.0.1` (este equipo). Para alcanzarlo desde el móvil, activa **Configuración → Acceso desde la red** y reinicia el servidor: pasará a escuchar en `0.0.0.0` con el mismo puerto, y la tarjeta muestra la dirección que hay que abrir en el móvil. La elección se guarda en la base de datos. La misma tarjeta permite cambiar el **puerto del servidor** (1024–65535; se guarda en la base de datos y se aplica en el siguiente arranque; un servidor empaquetado usa 9000 por defecto). Si `--addr` o `IWORKFLOW_ADDR` están definidos, tienen prioridad y ninguno de los dos ajustes surte efecto. La tarjeta muestra un **código QR** y un selector con las interfaces de red del equipo (por ejemplo, ethernet y Tailscale, cada una con su IP): elige la que el móvil pueda alcanzar y escanea el código. Con el token exigido, iworkflow se abre ya autenticado; sin él, el código contiene solo la dirección.

Siempre que el servidor sea accesible desde la red (por este ajuste, o por un `--addr` que no sea loopback, como el `0.0.0.0:9000` de `make dist` / `make run`), exige por defecto un **token de acceso**:

- El QR y el enlace de la tarjeta llevan el token (`https://<ip>:<puerto>/?token=…`) y siguen a la interfaz seleccionada. Al abrirlo, el token se guarda en una cookie y se redirige a una URL limpia, así que no queda en la barra de direcciones ni en el historial. Sin la cookie, el servidor muestra una página de acceso donde pegar el token.
- Al arrancar, el servidor escribe ese enlace en el log, que es la forma de obtenerlo en una máquina sin navegador.
- **Generar un token nuevo** en la tarjeta invalida el anterior al instante; los dispositivos que lo usaban deben volver a autenticarse.
- La exigencia es opcional: desmarca **Exigir el token de acceso** (se aplica en el siguiente arranque) para servir a la red sin él. En ese caso, cualquiera que llegue al puerto puede ejecutar comandos con tu usuario, así que úsalo solo en una red de total confianza.
- Un servidor solo en loopback (el valor por defecto) nunca pide el token.
- La línea de log de arranque con el enlace contiene el token: trata los logs del servidor como información sensible.
- Las escrituras (`POST`, etc.) que el navegador etiqueta con un `Origin` distinto del `Host` al que van se rechazan con 403, de modo que otra web no puede cambiar estos ajustes a través de tu navegador. Por eso, un reverse proxy debe reenviar el `Host` original.

El token es un secreto compartido. Su conexión usa HTTPS con un certificado autofirmado que ninguna autoridad avala, así que en una red no fiable es preferible una red privada como Tailscale (ver más abajo) o tu propio certificado (`IWF_TLS_CERT` / `IWF_TLS_KEY`).
