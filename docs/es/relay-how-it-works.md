# Cómo funciona el modo relay

> 🇬🇧 [English version](../relay-how-it-works.md) · [← Modo relay](relay.md) · [← README](../../README.es.md)

Esta página explica, paso a paso, qué ocurre con una tarea que se ejecuta en un nodo. Sigue una tarea desde que la arrancas hasta que su trabajo se integra y sus copias se limpian. Para instalar y configurar los nodos, el modelo de seguridad y los límites, lee [Modo relay](relay.md).

Dos términos se usan a lo largo de la página:

- **Maestro**: el iworkflow que posee la tarea, la base de datos y la interfaz.
- **Nodo**: un proceso `irelay` en otro PC. No tiene interfaz y solo ejecuta lo que le pide el maestro.

## La vida completa de una tarea

```mermaid
sequenceDiagram
    actor U as Tú
    participant M as Maestro (iworkflow)
    participant N as Nodo (irelay)
    participant A as Agente (claude)

    Note over U,N: 1. Arranque
    U->>M: Arrancas la tarea (Ejecutar en: un nodo)
    M->>M: Comprobaciones que rechazan antes de reclamar
    M->>M: Reclama la tarea y prepara la base
    M->>N: Sube la base como paquete git
    N->>N: Verifica el paquete y lo trae a su caché
    M->>N: Crea el worktree de la tarea
    Note over U,N: 2. Ejecución
    M->>N: Abre el flujo de terminal (claude, hook claude)
    N->>A: Arranca claude en un pseudoterminal
    A-->>N: Salida y eventos de hooks
    N-->>M: Frames de terminal y flujo de eventos
    M-->>U: La terminal, el árbol, el diff
    Note over U,N: 3. Final
    M->>N: Commitea el trabajo pendiente (commit WIP)
    M->>N: Trae la rama de la tarea como paquete
    M->>M: La guarda en refs/relay/nodo/tarea
    Note over U,N: 4. Sincronización y limpieza
    M->>N: Elimina el worktree, solo si la rama y el worktree coinciden
    N->>N: Elimina el worktree y la rama
    M->>M: Revisa e integra desde su copia, y libera la referencia
```

## 1. Las piezas y quién es dueño de cada una

| Pieza | Maestro | Nodo |
|---|---|---|
| Tareas, estado, prompts y ajustes | Sí, en su base de datos | No |
| Interfaz | Sí | No, no tiene interfaz |
| Repositorios y credenciales | Sí: los repositorios reales, origin y toda credencial de git o de agente | Solo repositorios de caché, bajo `relay-cache/` en una raíz permitida. No tienen remoto |
| Worktrees de las tareas | Conoce sus rutas | Los crea y los elimina, dentro de sus raíces permitidas |
| Agente | Nombra el programa y sus flags | Ejecuta `claude` desde su propio `PATH`, con su propio login |
| Certificado | En la carpeta `relay/` de sus datos | En su `--data-dir` (`~/.irelay` por defecto) |

El nodo no tiene estado de tareas propio. Todo lo que hay en su caché y en sus worktrees llega con las transferencias del maestro, así que se puede reconstruir a partir de ellas. Sus únicos otros ficheros son su certificado y los ajustes de hooks y los ficheros de eventos de sus agentes.

## 2. Confianza entre los dos

1. Cada lado tiene su propio certificado. El maestro llama al nodo por HTTP/2 con **TLS mutuo**.
2. **Las huellas se fijan en los dos sentidos.** El nodo solo acepta el maestro cuya huella recibió al arrancar (`--master-fingerprint`). El maestro solo acepta el nodo cuya huella fijaste al añadirlo. Ningún lado comprueba nada más sobre el otro.
3. **Handshake.** El maestro envía `GET /relay/v1/hello` con la cabecera `Relay-Protocol-Version: 3`. Si las versiones coinciden, el nodo responde con su nombre y su huella. Si no coinciden, responde HTTP 426 y nombra las dos versiones. Todas las rutas posteriores comprueban la misma cabecera.
4. **Raíces permitidas.** El nodo resuelve cada ruta que recibe a su ubicación real y solo trabaja dentro de sus raíces. Una ruta que sale de ellas, o un enlace simbólico que sale, se rechaza con `outside_roots` (HTTP 403).

*Quién actúa:* quien administra el nodo define sus raíces y la huella del maestro una vez. Tú fijas la huella del nodo en el maestro al añadirlo.

## 3. Elegir el nodo y los rechazos antes de reclamar

1. En el formulario de la tarea, dentro de **Opciones avanzadas**, **Ejecutar en** lista **Este PC** y cada nodo activo. Solo puedes cambiarlo mientras la tarea está en backlog.
2. Al arrancar la tarea, el maestro hace estas comprobaciones **antes de reclamar la tarea**, en este orden. La primera que falla detiene el arranque:
   - El nodo tiene que estar activo y ser conocido por el maestro.
   - El agente tiene que estar en modo **Terminal**. El modo Chat (stream-json) se rechaza.
   - La tarea no puede tener imágenes adjuntas.
   - La tarea no puede ser multiproyecto.
   - La tarea no puede tener proyectos relacionados.
   - El agente tiene que ser Claude Code, pi o gentle-shell. Cursor y agy se rechazan en un nodo.
3. Cada rechazo deja la tarea en **backlog**, con un mensaje en tu idioma (inglés, español, chino, alemán o francés). No se crea nada en el nodo y no se le envía nada.

*Quién actúa:* tú, en el formulario; el maestro hace las comprobaciones. Para un rechazo no se envía nada al nodo.

## 4. Arranque: el código viaja al nodo

1. **El maestro reclama la tarea** (backlog → iniciando). La reclamación solo se aplica si la tarea sigue con el nodo que se cargó.
2. **El maestro prepara la rama base**:
   - Para una base como `origin/main`, primero actualiza esa rama desde origin. Si la actualización falla (el remoto no responde, se agota el tiempo o deniega el acceso), el arranque se detiene. Nunca se envía una copia antigua en su lugar.
   - Para una base local, usa su commit local, incluidos los commits sin subir.
   - Empaqueta solo la historia **commiteada** de la base en un paquete git. Los cambios sin commitear nunca viajan. En cada arranque se envía la historia completa de la base.
3. **El maestro sube el paquete** al nodo con `POST /relay/v1/git/bundle`, por la misma conexión HTTP/2 que usan los demás canales.
4. **El nodo lo verifica y lo guarda.** Ejecuta `git bundle verify`, trae el paquete a un repositorio de caché bajo `relay-cache/` en una de sus raíces, y rechaza cualquier ruta fuera de sus raíces.
5. **El nodo crea el worktree de la tarea** sobre la rama de la tarea. Además registra el commit base del que nació el worktree, para que un diff posterior no necesite al maestro.
6. **Si algo falla**, el maestro deshace la reclamación y la tarea vuelve a **backlog** con el error visible. Los worktrees que este arranque ya había creado se eliminan junto con su rama.

*Quién actúa:* el maestro prepara y envía; el nodo verifica, guarda y crea. El nodo nunca habla con origin, y ninguna credencial de git sale del maestro.

## 5. El agente se ejecuta en el nodo

1. **El maestro abre el flujo de terminal** con `POST /relay/v1/terminal`. El primer frame es una petición JSON con la carpeta (el worktree de la tarea, relativo a la raíz del nodo, con barras normales), el nombre del programa (`claude`, `pi` o `gentle-shell`), sus flags, el nombre del hook (`claude` para Claude Code, `pi` para pi y gentle-shell) y el tamaño de la terminal.
2. **El nodo comprueba el programa.** Lo busca en su propio `PATH`, o en su ruta `--agent-bin`. Si falta, el nodo rechaza con `program_not_found` (HTTP 422) y nombra el programa que hay que instalar o configurar en ese nodo.
3. **El nodo escribe los ajustes de hooks de este arranque.** El fichero tiene un nombre propio de este arranque y está bajo `relay-cache/agent-hooks/`, en una carpeta por worktree. Registra los hooks de Claude Code (`UserPromptSubmit`, `Stop`, `Notification`, `PostToolUse` y `PermissionDenied`). Cada hook ejecuta el binario `irelay` del propio nodo, que escribe los eventos en `relay-cache/agent-events/`. Los ajustes se pasan a `claude` con `--settings`.
4. **El programa arranca en un pseudoterminal** (ConPTY en Windows).
5. **Los frames circulan en los dos sentidos.** Cada frame es un byte de tipo, una longitud de 4 bytes y la carga. El maestro envía los frames de entrada y de cambio de tamaño, y el nodo devuelve la salida. La carga de un frame no puede superar 64 KiB. Un cambio de tamaño debe estar entre 1 y 1000 filas y columnas. El último frame es el de salida, con el código de salida del programa (`-1` si lo mataron).
6. **Cuando el arranque termina**, borra su propio fichero de ajustes.

Para `pi` y `gentle-shell` el nodo no usa ajustes. Escribe la extensión de pi que incorpora, en un fichero propio del arranque, y la carga con `-e`. Fija `IWF_SIDE_CHANNEL` (el fichero de eventos de la tarea) y `GENTLE_SHELL_INTERACTIVE_HOST=1` en el entorno del programa. La extensión escribe las mismas líneas que en este PC, y el arranque borra su fichero al terminar.

La terminal que ves es esta sesión. El agente se ejecuta con el entorno propio del nodo. El maestro no envía ningún secreto, y los logins de cada agente se configuran a mano en el nodo.

*Quién actúa:* tú usas la terminal; el maestro la retransmite; el nodo ejecuta el programa.

## 6. Lo que ves mientras corre

- **Árbol de ficheros, visor de ficheros, cambios de git y búsqueda de contenido** se leen a través del nodo: el árbol (`worktree/tree`), un fichero de texto (`worktree/read`), la versión commiteada de un fichero (`worktree/base`), el estado de git (`worktree/changes`), la lista de ficheros (`worktree/files`), la búsqueda de contenido (`worktree/search`) y las imágenes (`worktree/image`).
- **El diff en vivo** se calcula en el nodo, contra el commit base registrado al crear el worktree (`worktree/diff`).
- **No se ofrece una nueva sesión para una tarea de nodo.** Una tarea en terminal no tiene nueva sesión, ni aquí ni en un nodo: el botón se oculta, y una petición de nueva sesión se rechaza antes de preguntar al nodo.
- **Las escrituras se rechazan.** Guardar, preparar, quitar de preparación, descartar y commitear un fichero de una tarea remota devuelven un mensaje que indica que solo el agente del nodo cambia sus ficheros. El mensaje está traducido.
- **Los eventos de hooks y notificaciones** llegan del nodo al maestro por el flujo de eventos (`POST /relay/v1/events`). El nodo envía un frame por evento, con número de secuencia, tipo, tarea y carga. Un flujo sin actividad recibe un latido cada 15 segundos. El maestro considera 45 segundos de silencio como un nodo caído y vuelve a conectar, con una espera que empieza en 1 segundo, se duplica y se detiene en 1 minuto. La espera se reinicia cuando un flujo entrega un evento o permanece abierto al menos 30 segundos.

*Quién actúa:* tú lees; el maestro pide al nodo; el nodo responde desde el worktree.

## 7. Final: el trabajo vuelve

1. **La tarea termina.** El maestro pide al nodo que commitee el trabajo pendiente con `worktree/commit`. El nodo ejecuta `git add -A` y hace un **commit WIP**: los ficheros trackeados y los no trackeados que git no ignora. Si no hay nada pendiente, no se hace commit.
2. **El maestro trae la rama.** `branch/bundle` devuelve un paquete de la rama de la tarea y la cabeza que el nodo tiene, en la cabecera `X-Relay-Branch-Head`. El maestro guarda la rama en **`refs/relay/<nodo>/<tarea>`** de su propio repositorio.
3. **El maestro pide al nodo que elimine el worktree**, pero solo después de tener esa copia. Envía a `worktree/remove` la cabeza que confirmó. El nodo elimina el worktree y la rama solo si:
   - la rama, cuando todavía existe, apunta al commit confirmado (si no: `head_moved`, HTTP 409), y
   - el worktree está limpio (si no: `worktree_dirty`, HTTP 409).
   Un rechazo deja el worktree como está. El maestro reintenta, y la siguiente sincronización vuelve a commitear los cambios pendientes antes de traer la rama, así que un worktree sucio se limpia cuando el trabajo queda commiteado.
4. **Cuando la rama ya no existe**, el nodo elimina el worktree con `git worktree remove --force`. Eso borra también los **ficheros ignorados** del worktree. Es el comportamiento aceptado: el nodo no guarda copia de los ficheros ignorados.

*Quién actúa:* el maestro decide y confirma; el nodo commitea y elimina.

## 8. Nodo sin conexión

1. Si el nodo no responde cuando la tarea termina, la tarea muestra la insignia **Pendiente de sincronizar**. El estado pendiente se guarda en la base de datos del maestro, así que sobrevive a un reinicio del maestro.
2. El maestro reintenta la sincronización **cada 30 segundos**.
3. **Una sincronización a la vez por tarea.** La sincronización, la reanudación, la nueva sesión y el reinicio por proyectos relacionados comparten un turno por tarea, así que dos de ellos nunca cambian el worktree a la vez.
4. **Antes de eliminar nada**, el maestro vuelve a leer la tarea. Una tarea que se reanudó mientras tanto nunca se elimina.
5. **Las copias antiguas se liberan.** Cuando una tarea se reanuda, su worktree vuelve a estar activo, así que el maestro libera la copia de su último resultado.

*Quién actúa:* nadie tiene que hacer nada; cuando el nodo vuelva a estar en línea, el siguiente reintento completa la sincronización.

## 9. Revisión e integración en el maestro

1. **El diff, el rango de pin y la integración se ejecutan en el maestro** desde la copia en `refs/relay/<nodo>/<tarea>`. No hace falta el nodo.
2. **Antes de que exista la copia**, estas acciones fallan de forma cerrada con un mensaje de "todavía no está sincronizado", traducido como los demás rechazos.
3. **Después de integrar o descartar**, el maestro libera la copia. Si la liberación falla, la pasada de limpieza que se ejecuta cada 30 segundos la borra más tarde.
4. **Descartar una tarea que nunca se sincronizó** elimina su worktree en el nodo, con el mejor esfuerzo posible. Si el nodo está sin conexión, el maestro lo registra en el log y el worktree tiene que eliminarse a mano en el nodo.

*Quién actúa:* tú revisas e integras en el maestro.

## 10. Qué se limpia, y dónde

| Dónde | Qué | Cuándo |
|---|---|---|
| Nodo | El worktree de la tarea y su rama | Después de que el maestro confirme su copia, o al descartar una tarea que nunca se sincronizó (con el mejor esfuerzo posible) |
| Nodo | Los ajustes de hooks de un arranque | Cuando el arranque termina. Los ajustes que deja un nodo que se paró durante un arranque se barren después de 24 horas, como mucho una vez por hora |
| Nodo | Ficheros de eventos de los agentes | Se eliminan cuando llevan 7 días sin cambiar |
| Maestro | `refs/relay/<nodo>/<tarea>` | Después de integrar o descartar. También cuando la tarea se reanuda. Si la liberación falla, la pasada de limpieza la reintenta |

## 11. Cuando algo falla

| Fallo | Qué pasa | Qué haces |
|---|---|---|
| El nodo está desactivado, eliminado o es desconocido al arrancar | El arranque se rechaza antes de reclamar. La tarea se queda en backlog y no se crea nada en el nodo | Activa el nodo, o elige **Este PC** |
| Un rechazo del arranque (chat, imágenes, multiproyecto, proyectos relacionados, otro agente) | La tarea se queda en backlog y no se crea nada en el nodo | Cambia el ajuste que indica el mensaje, o ejecuta la tarea en este PC |
| No se puede actualizar la base desde origin | El arranque se detiene, la tarea vuelve a backlog y no se envía nada | Revisa el remoto y reintenta |
| La rama base no existe en origin | El arranque se detiene y la tarea vuelve a backlog | Usa una base que exista |
| El nodo no responde durante la subida o la creación del worktree | El arranque se detiene y la tarea vuelve a backlog | Devuelve el nodo a línea y arranca de nuevo |
| El nodo no tiene `claude` en su `PATH` | El arranque falla y la tarea termina en **fallida**. El worktree se queda en el nodo | Instala `claude` en el nodo, configura su login y reanuda la tarea |
| El nodo cae mientras la tarea corre | La terminal y las lecturas en vivo fallan hasta que el nodo vuelve a responder. Los eventos de hooks se reanudan cuando el flujo de eventos vuelve a conectar | Espera, o devuelve el nodo a línea |
| El nodo está sin conexión cuando la tarea termina | **Pendiente de sincronizar**. El maestro reintenta cada 30 segundos | Nada. Devuelve el nodo a línea |
| El worktree del nodo tiene cambios sin commitear al eliminarlo | El worktree se conserva (`worktree_dirty`) y la sincronización reintenta | Nada. La siguiente sincronización commitea los cambios pendientes |
| La rama del nodo cambió después de que el maestro la confirmara | El worktree se conserva (`head_moved`) | Revisa la rama en el nodo; la siguiente sincronización repite la confirmación |
| Intentas revisar o integrar antes de la sincronización | Se rechaza con un mensaje de "todavía no está sincronizado" | Espera a la sincronización, o devuelve el nodo a línea |
| Descartas una tarea que nunca se sincronizó y el nodo está sin conexión | El maestro no puede eliminar el worktree del nodo y lo registra | Elimina ese worktree a mano en el nodo |
| Guardar un fichero, preparar, quitar de preparación, descartar o commitear en una tarea remota | Se rechaza con el mensaje de solo lectura | Deja que el agente del nodo haga el cambio, o ejecuta la tarea en este PC |
| El maestro y el nodo usan versiones distintas del protocolo | Se rechaza en el handshake (HTTP 426) y el mensaje nombra las dos versiones | Recompila el lado más antiguo desde el mismo código |
| El nodo presenta otro certificado distinto al fijado | El nodo muestra **Certificado no fiable** y no se usa | Revisa la huella, o copia la nueva desde el nodo |

## Rutas del protocolo

Todas estas rutas las sirve el nodo. Todas son `POST`, salvo el handshake, que es `GET`. Cada ruta comprueba la cabecera de versión del protocolo, y cada una trabaja solo dentro de las raíces del nodo.

| Ruta | Para qué sirve |
|---|---|
| `GET /relay/v1/hello` | Handshake: el nombre y la huella del nodo, o HTTP 426 si la versión no coincide |
| `POST /relay/v1/git/bundle` | Subida de un paquete base |
| `POST /relay/v1/git/worktree/create` | Crea el worktree de la tarea y su rama |
| `POST /relay/v1/git/worktree/exists` | Comprueba que un worktree existe |
| `POST /relay/v1/git/worktree/remove` | Elimina un worktree y su rama, solo si la cabeza confirmada coincide y el worktree está limpio |
| `POST /relay/v1/git/worktree/commit` | Hace el commit WIP del trabajo pendiente |
| `POST /relay/v1/git/branch/bundle` | Paquete de la rama de la tarea, con su cabeza en `X-Relay-Branch-Head` |
| `POST /relay/v1/git/worktree/diff` | Diff en vivo o commiteado del worktree |
| `POST /relay/v1/git/worktree/tree` | Lista una carpeta del worktree |
| `POST /relay/v1/git/worktree/read` | Lee un fichero de texto UTF-8 |
| `POST /relay/v1/git/worktree/base` | Versión commiteada de un fichero |
| `POST /relay/v1/git/worktree/changes` | Estado de git del worktree |
| `POST /relay/v1/git/worktree/files` | Ficheros del worktree que git no ignora |
| `POST /relay/v1/git/worktree/search` | Búsqueda de contenido en el worktree |
| `POST /relay/v1/git/worktree/image` | Lee o comprueba una imagen del worktree |
| `POST /relay/v1/terminal` | El flujo de terminal del agente |
| `POST /relay/v1/events` | El flujo de eventos de hooks y notificaciones |

Para la instalación, el modelo de seguridad y los límites, lee [Modo relay](relay.md).
