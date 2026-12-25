# iworkflow

> 🇬🇧 English version: [README.md](README.md)

**iworkflow es un ADE (Agentic Development Environment)**: una aplicación web autoalojada para lanzar, seguir y revisar varios agentes de código con IA en paralelo. En lugar de editar ficheros tú mismo, gestionas **tareas**: cada una ejecuta un agente en su propio git worktree y revisas el diff antes de que nada llegue a tu rama.

<p align="center">
  <img src="docs/media/task-graph.gif" alt="Grafo de tareas de iworkflow: las tareas encadenadas esperan a sus predecesoras, y una tarea integrada arranca sus sucesoras automáticamente" width="1100" />
  <br />
  <sub>Encadena tareas en un tablero; cuando una se integra, las que dependen de ella arrancan solas.</sub>
</p>

> **Estado:** temprano y en desarrollo activo. Se ejecuta en tu propia máquina, no tiene cuentas de usuario (solo un token de acceso opcional para la red) y es *source-available* (PolyForm Shield 1.0.0), no open source aprobado por la OSI. Consulta [Licencia](#licencia).

## Características

- **Agentes en paralelo, un solo lugar**: lanza y dirige `gentle-shell`, `pi`, `claude`, `cursor` o `agy` a la vez.
- **Aislamiento por diseño**: cada tarea tiene su propio **git worktree**, así que los agentes nunca se pisan.
- **Revisar, no rehacer**: cuando un agente termina, lees su diff y lo integras (`merge --no-ff`) o lo descartas.
- **Tareas multiproyecto**: una tarea puede editar varios repositorios a la vez, cada uno en su propio worktree y rama; [cómo funciona](docs/es/multi-project.md).
- **Grafo de tareas**: encadena tareas en un tablero; una tarea arranca sola en cuanto sus predecesoras están integradas.
- **Límites de uso de un vistazo**: una barra de uso muestra las ventanas de cinco horas y semanal de Claude y Codex, y las tareas detenidas por un límite se reanudan cuando este se renueva.
- **Hooks de tareas**: ejecuta scripts o prompts de agente antes o después de que una tarea arranque o termine, por proyecto.
- **Preguntas laterales btw**: pregunta por el contexto de una tarea en una ventana de solo lectura que nunca entra en la conversación del agente (runtimes Claude, pi y gentle-shell). Cada ventana es una conversación: los seguimientos van en la misma ventana y solo ven su propio contexto. Las conversaciones se guardan con la tarea, sobreviven a un reinicio y se listan en Acciones → Preguntas btw; [cómo funciona](docs/es/btw.md).
- **Bots**: agentes configurables con su propia memoria (SQLite y RAG), skills markdown y de script, programaciones, un historial de cambios revertible y un chat. Trabajan solo dentro de un directorio asignado: salir de él, o una acción web sensible, te pregunta antes; [cómo funciona](docs/es/bots.md).
- **Resúmenes de trabajo**: elige dos fechas y obtén un informe conciso en Markdown de las tareas hechas o a medias, con enlaces a Jira/MR, que puedes ver y descargar en PDF; [cómo funciona](docs/es/summaries.md).
- **Integrado**: GitLab / GitHub (estado de MR/PR y CI), Jira Server / Data Center y memoria de Engram.
- **Mobile-first**: consulta el progreso, responde a una pregunta del agente e integra desde el móvil (a través de Tailscale).
- **Modo relay**: ejecuta una tarea en otro PC a través de un nodo pequeño sin interfaz (`irelay`) y úsala como si se ejecutara en el tuyo; [cómo funciona](docs/es/relay-how-it-works.md).
- **Espacio de trabajo con pestañas, estilo IDE**: tablero, tarea, diff, terminal y editor de ficheros como pestañas arrastrables y divisibles, además de dictado por voz para los prompts.
- **Búsqueda por contenido**: escribe en el árbol del proyecto para dejar solo los ficheros con coincidencias (literal por defecto, con interruptores de mayúsculas, regex y palabra completa; ripgrep con respaldo en Go); al abrir una coincidencia, el fichero salta a ella, y `Ctrl+F`, `F3` / `Shift+F3` o las flechas recorren las coincidencias.
- **Tu aspecto**: esquema de color, temas de color, paneles de cristal con transparencia y desenfoque ajustables, burbujas de chat redondeadas y ventana de escritorio translúcida, todo guardado en el servidor; [cómo cambiarlo](docs/es/appearance.md).
- **Aplicación de escritorio**: un instalador de Electron para Linux, macOS y Windows envuelve el mismo servidor.

iworkflow no impone ningún flujo de trabajo: cada agente usa la configuración y los plugins que ya tengas instalados, más el `AGENTS.md` del proyecto. Por debajo, los agentes se manejan por RPC (o ACP / stream-json, según el runtime). Está construido con Go (`net/http` + `chi`), SSR con `templ` y `htmx`, Tailwind CSS, `sqlc` y SQLite.

## Arranque rápido

```bash
git clone https://github.com/plopezm/iworkflow.git
cd iworkflow
make dev                    # https://127.0.0.1:9000 (autofirmado: acepta el aviso del navegador una vez)
```

Necesitas `git`, Go, `templ`, `tailwindcss` y al menos un CLI de agente instalado y con sesión iniciada. Después registra un workspace, escribe un prompt, sigue al agente en vivo, revisa el diff e intégralo. El recorrido completo está en [Arranque rápido](docs/es/getting-started.md).

> **Seguridad:** iworkflow solo se protege con un token de acceso opcional y lanza agentes que ejecutan comandos con tu usuario. No lo expongas a redes no confiables.

<p align="center">
  <img src="docs/media/task-review.gif" alt="Revisión de una tarea en iworkflow: lanzar un agente, seguirlo en vivo, revisar su diff e integrarlo" width="1000" />
  <br />
  <sub>Una tarea de principio a fin: lanzar, seguir al agente en vivo, revisar el diff e integrar.</sub>
</p>

## Servidor, aplicación de escritorio y nodo relay

Cada release (tags `v*`) publica tres artefactos para Linux x86_64, Windows x86_64 y macOS (Apple Silicon e Intel; los de macOS son de mejor esfuerzo):

- **Aplicación de escritorio** (un AppImage, `.exe` o `.dmg` llamado `iworkflow-<versión>-…`): el instalador. Ejecuta el servidor y lo muestra en una ventana.
- **Servidor sin interfaz** (`iworkflow-server-<versión>-<os>.tar.gz` o `.zip`): el mismo servidor web sin ventana, que nunca abre un navegador. El archivo contiene el binario `iworkflow-server`, `site/` y las librerías de voz. Detalles en [Producción](docs/es/production.md#servidor-sin-interfaz).
- **Nodo relay** (`irelay-<versión>-<os>.tar.gz` o `.zip`): el binario `irelay` estático del [modo relay](#modo-relay), sin nada que instalar.

### Qué es cada binario

Hay tres programas. La app de escritorio no es un cuarto: es una ventana alrededor de `iworkflow`.

| | `iworkflow` | `iworkflow-server` | `irelay` |
|---|---|---|---|
| Qué es | El servidor web | El mismo servidor web | Un nodo relay que ejecuta tareas de otro PC |
| De dónde sale | Dentro de la app de escritorio; `make build` | Archivo `iworkflow-server-*`; `make server` | Archivo `irelay-*`; `make irelay` |
| Interfaz web | Sí | Sí | No |
| Abre el navegador | Sí, salvo con `--no-open` | Nunca | No |
| Base de datos y ajustes | `~/.iworkflow` | `~/.iworkflow` | Ninguno; solo su certificado, en `~/.irelay` |
| Dirección por defecto | `127.0.0.1:9000` | `127.0.0.1:9000` | `:9443` (todas las interfaces), TLS mutuo |
| Qué necesita al lado | `site/` y librerías de voz | `site/` y librerías de voz | Nada en su carpeta; `git` y las CLI de los agentes en la máquina |

- **En tu propio PC**, usa la app de escritorio (o `iworkflow` compilado del código).
- **En una máquina a la que entras desde otros dispositivos**, usa `iworkflow-server`.
- **En un PC que solo presta su capacidad a tu iworkflow**, usa `irelay`.

`iworkflow` e `iworkflow-server` comparten la carpeta de datos, así que ejecuta solo uno a la vez en cada máquina. Un ajuste de red guardado puede cambiar su dirección; `--addr` tiene prioridad. `irelay --version` imprime la versión del protocolo relay, no la del release.

Para servir la interfaz web desde una máquina sin escritorio, arranca el servidor sin interfaz en una dirección a la que lleguen los demás dispositivos:

```bash
./iworkflow-server --addr 0.0.0.0:9000
```

Imprime un enlace con el token de acceso. Los demás dispositivos lo abren por HTTPS; el certificado es autofirmado, así que acéptalo una vez. Ver [Acceso desde otros dispositivos](docs/es/configuration.md#acceso-desde-otros-dispositivos).

## Modo relay

Ejecuta una tarea en otro PC y úsala como si se ejecutara en el tuyo. Un iworkflow es el **maestro**; cada uno de los otros PCs ejecuta **irelay**, un **nodo** pequeño sin interfaz. El maestro se conecta a cada nodo por HTTP/2 con **TLS mutuo**: cada lado fija la huella del certificado del otro. Le envía al nodo el código commiteado como paquete git, el agente se ejecuta en la terminal del nodo y, cuando la tarea termina, el nodo commitea su trabajo y el maestro guarda una copia en `refs/relay/<nodo>/<tarea>`. Las credenciales nunca salen del maestro, y un nodo nunca habla con origin.

Cómo funciona, en resumen (el recorrido paso a paso está en [Cómo funciona el modo relay](docs/es/relay-how-it-works.md)):

1. Creas la tarea y eliges un nodo en **Ejecutar en**. Algunas tareas se rechazan antes de crear nada en el nodo: modo chat, imágenes, multiproyecto, proyectos relacionados u otro agente que no sea Claude Code.
2. Al arrancarla, el maestro prepara la rama base (trayendo antes `origin` si la base es `origin/...`) y envía el código commiteado al nodo como paquete git. El nodo crea el worktree de la tarea.
3. El agente se ejecuta en la terminal del nodo. La terminal que ves es esa sesión, retransmitida por la conexión.
4. Mientras corre, el árbol de ficheros, los ficheros, los cambios y el diff se leen del nodo. Solo el agente del nodo puede cambiar sus ficheros. Los eventos de hooks y notificaciones vuelven al maestro.
5. Cuando la tarea termina, el nodo commitea su trabajo pendiente y el maestro guarda una copia en `refs/relay/<nodo>/<tarea>`.
6. Solo cuando el maestro tiene esa copia, el nodo elimina el worktree y la rama de la tarea, y solo si la rama no ha cambiado y el worktree está limpio.
7. Si el nodo está sin conexión, la tarea muestra **Pendiente de sincronizar** y el maestro reintenta cada 30 segundos, incluso tras reinicios.
8. Revisas e integras en el maestro, desde su copia. Ya no hace falta el nodo para eso.

Configuración en resumen:

1. Compila con `make irelay` (o `make irelay-cross` para Linux, macOS (Apple Silicon e Intel) y Windows) y copia el binario a cada nodo.
2. En el nodo, arranca `irelay --root <carpeta> --master-fingerprint <huella del maestro>`, con la huella del maestro copiada de **Configuración → Integraciones → Nodos relay** en iworkflow. Imprime su propia huella.
3. En iworkflow, abre **Configuración → Integraciones → Nodos relay → Añadir nodo** e introduce el nombre, el `host:puerto` y la huella del nodo.
4. En el formulario de la tarea, dentro de **Opciones avanzadas**, elige el nodo en **Ejecutar en**.

Los límites de esta versión: las tareas remotas se ejecutan solo en modo Terminal, y solo Claude Code, pi y gentle-shell se ejecutan en un nodo (cursor y agy no, y el modo chat no se soporta allí); los logins de los agentes se configuran a mano en cada nodo; las tareas multiproyecto, las imágenes y los proyectos relacionados se rechazan en un nodo; los sistemas operativos mezclados solo se han compilado, no ejecutado. La configuración completa, el modelo de seguridad y los límites están en [Modo relay](docs/es/relay.md).

## Más información

| Tema | Qué encontrarás |
|---|---|
| [Arranque rápido](docs/es/getting-started.md) | Requisitos, primer workspace, primera tarea, revisión e integración |
| [Espacio de trabajo, tablero y ciclo de vida](docs/es/workspace.md) | Espacio con pestañas, grafo de tareas, estados de la tarea, [límites de uso](docs/es/workspace.md#límites-de-uso), [hooks de tareas](docs/es/workspace.md#hooks-de-tareas) |
| [Tareas multiproyecto](docs/es/multi-project.md) | Una tarea sobre varios repositorios: cuándo usarla, cómo crearla, qué ve el agente y cómo encajan revisión, merge, GitLab/GitHub y Jira |
| [Modos del agente: Chat y Terminal](docs/es/agent-modes.md) | Cómo muestra una tarea a su agente, como chat o como el terminal del propio agente, y cómo elegir el modo |
| [Preguntas laterales btw](docs/es/btw.md) | Pregunta por una tarea sin tocar su conversación: la ventana `/btw` y sus seguimientos, la lista de conversaciones, atajos, qué se borra y los límites |
| [Bots](docs/es/bots.md) | Agentes con su propia memoria, skills y programaciones, confinados a un directorio: proveedores, permisos, la regla de lecturas web, memoria, skills, programaciones, historial de cambios y deshacer, chat y los límites |
| [Apariencia](docs/es/appearance.md) | Esquema y temas de color, transparencia de paneles y ventana, desenfoque, burbujas del chat, resplandor de acento |
| [Resúmenes de trabajo](docs/es/summaries.md) | Genera un informe en Markdown de las tareas hechas o a medias entre dos fechas, con enlaces a Jira/MR, y velo o descárgalo en PDF |
| [Integraciones](docs/es/integrations.md) | GitLab y GitHub, Jira, perfiles y modelos de Gentle AI, memoria de Engram |
| [Configuración](docs/es/configuration.md) | Variables de entorno, carpeta de datos, logs, dictado por voz, HTTPS, runtimes de agente, acceso por red |
| [Producción](docs/es/production.md) | Build de release, los tres artefactos, el servidor sin interfaz y su despliegue |
| [Aplicación de escritorio](docs/es/desktop.md) | Instalador de Electron, actualizaciones y workflow de release |
| [Móvil y Tailscale](docs/es/mobile.md) | Usarlo desde el teléfono, de forma segura |
| [Modo relay](docs/es/relay.md) | Ejecutar una tarea en otro PC: compilar y arrancar los nodos `irelay`, añadirlos en Configuración, el modelo de seguridad y los límites |
| [Cómo funciona el modo relay](docs/es/relay-how-it-works.md) | La vida de una tarea en un nodo, paso a paso: qué viaja, qué se guarda dónde y qué pasa cuando algo falla |
| [Desarrollo](docs/es/development.md) | Objetivos de make, tests y grabación de los GIFs |
| [Arquitectura](ARCHITECTURE.es.md) | Mapa del código: módulos, runtimes, persistencia, frontend |
| [Reglas del proyecto](AGENTS.md) | Reglas de código y de proceso para contribuidores y agentes |

## Licencia

Copyright 2026 Pablo López (plopezm). Distribuido bajo la [licencia PolyForm Shield 1.0.0](LICENSE).

Puedes usar, modificar y distribuir iworkflow libremente, también dentro de empresas y para trabajo comercial, pero no usarlo para ofrecer un producto que compita con él (por ejemplo, revenderlo u ofrecerlo como servicio alojado). Es una licencia *source-available*, no una licencia open source aprobada por la OSI.

Los recursos de terceros incluidos mantienen su propia licencia: xterm.js (MIT) y highlight.js (BSD-3-Clause) en `web/static/vendor/`, y las fuentes Instrument Serif y Martian Mono (SIL OFL 1.1) en `web/static/fonts/`. Las dependencias de Go se declaran en `go.mod`; las atribuciones están en [NOTICE](NOTICE).

## Apoya el proyecto

<p align="center">
  <a href="https://buymeacoffee.com/plopezm" target="_blank" rel="noopener">
    <img src="https://img.buymeacoffee.com/button-api/?text=Buy%20me%20a%20coffee&emoji=%E2%98%95&slug=plopezm&button_colour=FFDD00&font_colour=000000&font_family=Cookie&outline_colour=000000&coffee_colour=ffffff" alt="Invítame a un café" height="50" />
  </a>
</p>

Si iworkflow te ahorra tiempo, puedes invitarme a un café en **[buymeacoffee.com/plopezm](https://buymeacoffee.com/plopezm)**. ¡Gracias! ☕
