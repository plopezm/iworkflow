# Modo relay

> 🇬🇧 [English version](../relay.md) · [← README](../../README.es.md)

El modo relay ejecuta una tarea en **otro PC** mientras la usas como si se ejecutara en el tuyo. Un iworkflow es el **maestro**: posee la base de datos, la interfaz, los repositorios y las credenciales. Cada uno de los otros PCs ejecuta **irelay**, un **nodo** pequeño sin interfaz que solo hace lo que el maestro le pide: crea el worktree de la tarea, ejecuta la terminal del agente y reporta sus eventos.

Desde la tarea no cambia nada: la terminal, el árbol de ficheros, el diff, las ramas y el estado funcionan como en local. La diferencia es dónde se ejecuta el código, y que el trabajo vuelve al maestro cuando la tarea termina.

Para un recorrido paso a paso de la vida de una tarea (quién hace qué, qué viaja y dónde se guarda), lee [Cómo funciona el modo relay](relay-how-it-works.md).

## Configuración, paso a paso

El maestro necesita la dirección y el certificado de cada nodo. Cada nodo necesita la huella del certificado del maestro. Sigue los pasos en este orden.

### 1. Arranca el maestro una vez

El maestro crea su certificado la primera vez que arranca, en la carpeta `relay/` de sus datos (`~/.iworkflow/relay/` por defecto, o `$IWF_HOME/relay/`). Se reutiliza en cada arranque posterior, así que la huella que un nodo tiene fijada sigue siendo válida.

El maestro muestra su huella en **Configuración → Integraciones → Nodos relay**, en el campo de solo lectura **Huella del maestro (SHA-256)**. Esta es la forma de obtenerla: haz clic en el campo para seleccionarlo y cópialo. Ese es el valor que cada nodo recibe como `--master-fingerprint` en el paso 3.

Es el SHA-256 del certificado del maestro en formato DER: 64 dígitos hex. irelay quita los dos puntos y los espacios y pasa el valor a minúsculas antes de compararlo, así que una copia en cualquier combinación de mayúsculas y minúsculas, con dos puntos o con espacios, se acepta. Lo que no sean 64 dígitos hex después de eso detiene el nodo con código de salida 2.

Si no puedes abrir la interfaz, el mismo valor sale del fichero de certificado. Este comando funciona en Linux y macOS. Pega solo los 64 caracteres hex que imprime:

```bash
openssl x509 -in "${IWF_HOME:-$HOME/.iworkflow}/relay/relay-cert.pem" -outform DER | openssl dgst -sha256 | awk '{print $NF}'
```

`openssl dgst` pone una etiqueta delante de los dígitos (por ejemplo `SHA2-256(stdin)=`); el último campo son los dígitos, sea cual sea la etiqueta. Si moviste la carpeta de datos desde la pantalla de configuración, usa esa carpeta en lugar de `~/.iworkflow`.

### 2. Compila irelay

irelay es el binario de `cmd/irelay`. El Makefile lo compila:

| Objetivo | Resultado |
|---|---|
| `make irelay` | `bin/irelay` (o `bin/irelay.exe` en Windows), para la máquina donde compilas |
| `make irelay-cross` | `dist/irelay/irelay-<so>-<arquitectura>` para `linux/amd64`, `darwin/arm64`, `darwin/amd64` y `windows/amd64` (`.exe` en Windows). Define `IRELAY_TARGETS` para elegir otros |

Los binarios son estáticos (`CGO_ENABLED=0`), así que un nodo no necesita toolchain. No hay objetivo de instalación: copia el binario al nodo. La release publica el mismo binario en archivos llamados `irelay-<versión>-<os>.tar.gz` o `.zip`, para Linux x86_64, Windows x86_64, macOS arm64 y macOS x86_64. Todos los nodos deben compilarse con el mismo código que el maestro (ver [Límites](#límites)).

### 3. Arranca el nodo

En cada nodo, dale a irelay al menos una **raíz permitida** (una carpeta en la que puede trabajar) y la huella del maestro:

```bash
bin/irelay --root /home/ana/proyectos --name ana-pc --master-fingerprint <64 dígitos hex del paso 1>
```

La mayoría de los flags tienen una variable de entorno (`--version` no tiene), y un flag gana a su variable:

| Flag | Variable | Por defecto | Significado |
|---|---|---|---|
| `--root` | `IRELAY_ROOTS` (lista de rutas) | ninguna, obligatorio | Carpeta en la que puede trabajar el nodo. Repite el flag para más. Cada raíz se resuelve a su ruta real |
| `--master-fingerprint` | `IRELAY_MASTER_FINGERPRINT` | ninguna, obligatorio | Huella del certificado del maestro. El nodo solo acepta a este maestro |
| `--name` | `IRELAY_NAME` | el nombre del equipo | Nombre que el maestro muestra del nodo |
| `--listen` | `IRELAY_LISTEN` | `:9443` | `host:puerto` en el que escuchar |
| `--data-dir` | `IRELAY_DATA_DIR` | `~/.irelay` | Carpeta del certificado del nodo (`relay-cert.pem`, `relay-key.pem`) |
| `--max-bundle-bytes` | `IRELAY_MAX_BUNDLE_BYTES` | 2 GiB | Tamaño máximo de un paquete de código por subida |
| `--git-timeout` | `IRELAY_GIT_TIMEOUT` | `2m` | Límite de tiempo de un comando git |
| `--transfer-timeout` | `IRELAY_TRANSFER_TIMEOUT` | `10m` | Límite de tiempo de un comando git que lee un paquete |
| `--agent-bin` | `IRELAY_AGENT_BIN` (`nombre=ruta`, separadas por comas) | ninguna | Archivo que ejecuta un programa de agente cuando no está en el `PATH` del nodo. Repite el flag para más; un flag sustituye la entrada de la variable con el mismo nombre. El maestro nombra el programa, nunca una ruta |

El nodo informa de los programas de agente que puede ejecutar (`claude`, `pi`, `gentle-shell`): uno que está en su `PATH` o que tiene una ruta `--agent-bin`. El formulario de tarea ofrece, para un nodo elegido, solo los agentes que ese nodo puede ejecutar.

`irelay --version` imprime la versión del protocolo relay. Una raíz que falta o una huella no válida detienen el nodo al arrancar con código de salida 2 y un mensaje que nombra el problema.

Al arrancar, el nodo muestra un bloque como este:

```text
 irelay "ana-pc" is starting
   Listen:      :9443
   Fingerprint: <64 dígitos hex>

 Paste this fingerprint in iworkflow > Settings > Relay nodes.
```

El nodo crea su certificado en `--data-dir` en el primer arranque y lo reutiliza después, así que la huella no cambia entre reinicios. El certificado se renueva unos 30 días antes de caducar (es válido 825 días). **Un certificado renovado tiene una huella nueva**: después de una renovación, copia el valor nuevo en el maestro.

### 4. Añade el nodo en el maestro

En iworkflow abre **Configuración → Integraciones → Nodos relay** y pulsa **Añadir nodo**. Rellena:

- **Nombre** (de 1 a 60 caracteres).
- **Dirección (host:puerto)**, la dirección en la que escucha el nodo, alcanzable desde el maestro.
- **Huella (SHA-256)**, los 64 caracteres hex que mostró el nodo.

El maestro fija esa huella: solo habla con el nodo si el nodo presenta ese certificado. Un nombre o una dirección duplicados se rechazan. La tarjeta muestra después el estado del nodo:

| Estado | Significado |
|---|---|
| En línea | Alcanzable, con la huella y la versión que el maestro espera |
| Sin conexión | No alcanzable en este momento |
| Certificado no fiable | El nodo presenta otro certificado distinto al fijado. Revisa la huella, o si el nodo se reinstaló o se renovó |
| Versión incompatible | El nodo habla otra versión del protocolo |
| Sin comprobar | Todavía no se ha consultado |
| Revocado | Desactivado. Un nodo revocado nunca se usa. **Restaurar** lo vuelve a activar; **Eliminar** lo borra |

### 5. Ejecuta una tarea en el nodo

Crea la tarea como siempre. En el formulario, dentro de **Opciones avanzadas**, el selector **Ejecutar en** lista **Este PC** y cada nodo activo por su nombre. El selector solo aparece cuando hay algún nodo activo. Puedes cambiar el nodo de una tarea existente solo mientras está en backlog.

Elige el nodo, deja el agente en modo **Terminal** y usa **Claude Code**, **pi** o **gentle-shell**: los agentes que se ejecutan en un nodo, en su interfaz de terminal. Arranca la tarea. Cuando hay un nodo seleccionado, el formulario muestra dos avisos:

- *El repositorio local tiene cambios sin commitear. El nodo solo recibe código commiteado; los cambios sin commitear no se envían.* Aparece cuando el árbol local está sucio.
- *El agente del nodo no puede hacer push: el nodo no tiene credenciales de git.*

## Qué viaja entre el maestro y un nodo

| Elemento | Se envía al nodo | Notas |
|---|---|---|
| Código | Sí, como paquete git de la historia commiteada de la base | Se envía en cada arranque. Para una base como `origin/main`, el maestro primero trae esa rama de origin. Para una base local, el maestro envía su commit local, incluidos los commits sin subir. Los cambios sin commitear nunca se envían |
| Agente | El nombre del programa (`claude`), sus flags y el nombre del hook | El nodo ejecuta `claude` desde su propio `PATH`, con su propio entorno |
| Carpeta de la tarea | La ruta del worktree relativa a la raíz del nodo, con barras normales | No cruzan rutas absolutas del maestro |
| Terminal y eventos | Teclas y tamaño de la ventana hacia el nodo; salida, código de salida y eventos del agente de vuelta | Los hooks y las notificaciones del agente llegan al maestro por el flujo de eventos del nodo (S11) |
| Credenciales | **Nunca** | Ni credencial de git, ni token, ni contraseña, ni login del agente. Ver [Modelo de seguridad](#modelo-de-seguridad) |

El nodo nunca habla con origin: sus repositorios de caché no tienen remoto, así que no puede traer ni subir nada. Por la misma razón, el agente del nodo no puede hacer push.

## Sincronización del resultado

Cuando una tarea remota termina, el trabajo vuelve al maestro:

1. El nodo commitea todo lo pendiente del worktree de la tarea en un **commit WIP** (`git add -A`: ficheros trackeados y ficheros sin trackear que git no ignora).
2. El maestro trae la rama de la tarea a su propio repositorio, en **`refs/relay/<nodo>/<tarea>`**.
3. Solo cuando el maestro tiene esa copia, el nodo elimina el worktree y la rama de la tarea, y solo si la rama sigue apuntando al commit que el maestro confirmó y el worktree no tiene trabajo sin commitear. Una rama que se movió después conserva su worktree.

Un worktree con trabajo sin commitear se rechaza (`worktree_dirty`) y se conserva. El maestro reintenta después de que el nodo vuelva a commitear los cambios pendientes, así que se limpia cuando el trabajo queda commiteado. Cuando la rama ya no existe, el nodo elimina el worktree con `git worktree remove --force`, que también borra los **ficheros ignorados** del worktree (por ejemplo, la salida de la compilación). Ese es el comportamiento aceptado: el nodo no guarda copia de los ficheros ignorados.

El maestro guarda la copia, así que a partir de ahí el diff y la integración se hacen en el maestro. Mientras la tarea sigue en marcha, su diff se lee del nodo.

Si el nodo está sin conexión cuando la tarea termina, la tarea muestra la insignia **Pendiente de sincronizar**. El maestro reintenta cada 30 segundos hasta tener la copia, y ese estado pendiente sobrevive a un reinicio del maestro. El trabajo llega al maestro cuando la tarea termina; todavía no hay capturas periódicas.

## Modelo de seguridad

- **TLS mutuo sobre HTTP/2.** Cada lado presenta su propio certificado. El nodo solo acepta el maestro cuya huella recibió al arrancar. El maestro solo acepta el nodo cuya huella fijó al añadirlo. Un certificado que no coincide se rechaza.
- **Raíces permitidas.** El nodo resuelve cada ruta que recibe y solo trabaja dentro de sus raíces configuradas. Una ruta que sale de ellas, o un enlace simbólico que sale, se rechaza con `outside_roots`.
- **Comprobación de versión del protocolo.** Ambos lados anuncian una versión del protocolo en cada petición. Una discrepancia se rechaza en el handshake (HTTP 426) y el mensaje nombra las dos versiones. La versión actual es la **3**.
- **Ninguna credencial viaja.** Las credenciales de git, los tokens y las contraseñas se quedan en el maestro. El certificado de cliente TLS del maestro lo identifica; su clave privada solo se usa para firmar el handshake y nunca sale del maestro. La suite de tests comprueba las peticiones abiertas y los frames que el maestro envió durante su recorrido completo (subida del bundle, creación del worktree, apertura de la terminal, entrada y cambio de tamaño, flujo de eventos) buscando un secreto canario y nombres de cabecera con aspecto de credencial. También comprueba que ningún tipo de cable tiene un campo con aspecto de credencial. Los frames que el maestro envía después de ese recorrido no están cubiertos.
- **Los logins de los agentes son locales a cada nodo** (S14). Configúralos a mano en cada nodo: el nodo ejecuta el agente con su propio entorno.
- **La terminal de un nodo ejecuta el shell de login del nodo** cuando no se nombra ningún programa (el `$SHELL` del nodo). Cualquier otro programa que nombre el maestro debe existir en el `PATH` del nodo.
- **El nodo no guarda estado del maestro.** Sus repositorios de caché y sus worktrees se llenan con las transferencias del maestro.

> **Seguridad:** Quien pueda alcanzar el puerto de un nodo **y** tenga el certificado del maestro y su clave privada (los ficheros `relay-cert.pem` y `relay-key.pem` de la carpeta `relay/` del maestro) puede ejecutar programas dentro de las raíces permitidas de ese nodo. El nodo solo fija la huella del maestro y no comprueba nada más sobre quien se conecta.
>
> - Mantén el puerto de cada nodo en una red de confianza, o detrás de un cortafuegos que solo admita la dirección del maestro. No lo expongas a internet.
> - Usa un solo maestro por nodo. Un nodo se arranca con un único `--master-fingerprint`, así que acepta un solo maestro.
> - Protege la carpeta `relay/` del maestro como si fuera una clave privada: `relay-key.pem` es la credencial.
> - **Revocar** en iworkflow solo impide que el maestro llame a ese nodo. No cambia nada en el nodo, y no impide que un cliente que tenga el certificado del maestro se conecte.
> - Regenerar la identidad de un nodo (borra `relay-cert.pem` y `relay-key.pem` en su `--data-dir` y rearráncalo) le da una huella nueva, así que el maestro lo muestra como **Certificado no fiable** hasta que copies el valor nuevo en el maestro. No impide que un cliente que tenga el certificado del maestro se conecte, porque el nodo sigue aceptando la huella del maestro.
> - Para cortar el acceso a un certificado de maestro filtrado: borra `relay-cert.pem` y `relay-key.pem` en la carpeta `relay/` del maestro y arranca el maestro, que crea una identidad nueva y muestra su huella nueva. Después rearranca cada nodo con ese `--master-fingerprint` nuevo. Un nodo arrancado con la huella antigua rechaza al maestro.

## Sistemas operativos mezclados

El maestro y los nodos pueden ser Linux, macOS o Windows, en cualquier combinación. El protocolo de cable es neutro respecto al sistema (barras normales, sin rutas del sistema operativo), y las terminales del nodo usan un pseudoterminal de cada sistema.

`make irelay-cross` compila el nodo para `linux/amd64`, `darwin/arm64`, `darwin/amd64` y `windows/amd64`. **Solo se ha comprobado la compilación.** Todavía no se ha ejecutado un nodo ni una tarea en macOS ni en Windows.

## Checklist de aceptación manual (dos máquinas)

Haz esta lista en dos máquinas reales antes de confiar en el modo relay para pi o gentle-shell. Las pruebas automáticas usan programas de sustitución; esta lista usa el `claude`, `pi` y `gentle-shell` reales.

**Preparación.** La máquina A es el maestro (iworkflow) y la máquina B es el nodo (irelay). Cada máquina tiene su propio inicio de sesión en cada agente; no se copia nada de A a B. En B, `claude`, `pi` y `gentle-shell` están en el `PATH` de la shell que arranca irelay, o se indican con `--agent-bin`. Anota la versión de cada uno (`irelay --version`, `claude --version`, `pi --version`, `gentle-shell --version`).

Para cada paso, anota aprobado o fallido y las notas.

1. **Capacidades.** Arranca irelay en B con los tres programas. En el formulario de tarea de A, elige B en "Ejecutar en": el selector de agente muestra Claude Code, pi y gentle-shell. Arranca irelay en B sin gentle-shell (o con `--agent-bin gentle-shell=/ruta/que/no/existe`): gentle-shell sale de la lista. Si se fuerza al arrancar, se rechaza antes de reclamar la tarea: la tarea queda en backlog y no se crea nada en B.
2. **Claude Code.** Una tarea en B abre su terminal y el agente trabaja en la carpeta de la tarea bajo la raíz de B. Un permiso pedido por el agente se responde desde la terminal de A. Los cambios de archivos aparecen en el diff en vivo de A.
3. **pi.** Igual que en el paso 2. El estado de ejecución (inicio y fin) llega a A. Cierra la terminal y reanuda con `--continue`: la reanudación se ejecuta en el mismo nodo y en la misma carpeta.
4. **gentle-shell.** Igual que en el paso 2, con sus diálogos mostrados en la terminal de A.
5. **Sincronización del resultado.** Con A apagado o sin red, el resultado de B aparece como "Pendiente de sincronizar". Cuando A vuelve, la copia llega a `refs/relay/<nodo>/<tarea>` y la etiqueta desaparece.
6. **Rechazos.** Una tarea en modo Chat, o con cursor o agy, se rechaza en B. No se crea ninguna carpeta en B.
7. **Caída del nodo.** Interrumpe irelay en B durante una tarea. A muestra el nodo sin conexión y la terminal termina. Reinicia B: la carpeta de la tarea sigue ahí.
8. **Credenciales.** B no tiene copia de la configuración ni de los inicios de sesión de A. Los registros de B no muestran la contraseña de ninguna URL remota.

## Límites

Estos son los límites del modo relay en esta versión:

- **No se ofrece una nueva sesión para una tarea de nodo.** Una tarea en terminal no tiene nueva sesión, ni aquí ni en un nodo: el botón se oculta, y una petición de nueva sesión se rechaza antes de preguntar al nodo, así que nada cambia en el nodo.
- **Las tareas remotas se ejecutan solo en modo Terminal.** Una tarea en un nodo configurada en **Chat** (stream-json) se rechaza al arrancar con un mensaje que indica que los nodos solo ejecutan sus agentes en modo terminal. La tarea se queda en backlog, sin worktree creado en el nodo.
- **Solo Claude Code, pi y gentle-shell se ejecutan en un nodo, en modo Terminal.** Cursor y agy se rechazan en un nodo, y el modo chat no se soporta allí. Cualquier otro agente se rechaza antes de reclamar la tarea. La tarea se queda en backlog y no se crea nada en el nodo. Elige uno de los agentes soportados, o ejecuta la tarea en este PC.
- **Un nodo sin Claude Code rechaza el inicio antes de reclamar.** Antes de reclamar la tarea se le pregunta al nodo qué programas ejecuta. Un nodo que no tiene el programa rechaza el inicio, sin crear nada en él. Un nodo anterior a la ruta de capacidades solo se fía de Claude Code; para cualquier otro agente el inicio se rechaza y el mensaje pide actualizar irelay en el nodo.
- **Los logins y los binarios de los agentes se configuran a mano en cada nodo.** Las variables del maestro, como `IWF_CLAUDE_BIN`, no se aplican a un nodo, que usa `claude` de su propio `PATH`.
- **La configuración de shell del maestro no se aplica a las terminales de los nodos.** La terminal de una tarea remota arranca el shell de login del nodo.
- **Las tareas multiproyecto, las imágenes y los proyectos relacionados se rechazan en un nodo.** Se rechazan antes de reclamar la tarea, así que la tarea se queda en backlog y no se crea nada en el nodo.
- **Las tareas remotas son de solo lectura en el visor de ficheros.** El árbol de ficheros, el visor, los cambios de git y la búsqueda de contenido se leen a través del nodo. Guardar, preparar, quitar de preparación, descartar y commitear se rechazan con un mensaje: solo el agente del nodo cambia sus ficheros.
- **Cada arranque envía toda la historia de la base.** Todavía no se usan los commits que ya conoce el nodo, así que cada paquete es completo, no incremental.
- **Solo viaja código commiteado.** Los cambios sin commitear del repositorio local no se envían; el formulario avisa cuando el árbol está sucio.
- **Los nodos deben recompilarse junto con el maestro.** La versión del protocolo se comprueba en el handshake: un nodo compilado con una versión anterior se rechaza, y también un maestro con una anterior. Recompila todos a la vez.
- **Una renovación del certificado cambia la huella del nodo.** Copia la huella nueva en el maestro.

**Mensajes.** Los avisos y los mensajes de estado del modo relay se muestran en inglés, español, chino, alemán y francés. Un fallo del nodo que no es un rechazo concreto muestra un único mensaje genérico en los mismos cinco idiomas.

### Lagunas conocidas

Son problemas abiertos de esta versión, no decisiones de diseño:

- Los hooks y las notificaciones del agente no se han comprobado de extremo a extremo con un Claude Code o un pi reales. pi y gentle-shell en un nodo solo se han comprobado con un programa de sustitución.
- No se ha ejecutado nada en macOS ni en Windows (ver [Sistemas operativos mezclados](#sistemas-operativos-mezclados)).
- Un worktree con más de 50.000 rutas cambiadas no tiene lista de cambios: la vista muestra un mensaje en lugar de una lista parcial.
- La redacción de URLs remotas en los logs y los errores se basa en patrones. Oculta el userinfo de una URL (también una contraseña con un `/` sin escapar), el usuario y la contraseña de un remoto estilo scp (`usuario:token@host:ruta`) y los parámetros de consulta con nombre de credencial. Una credencial escrita de otra forma no quedaría oculta.
- Las traducciones al chino, alemán y francés no han sido revisadas por una persona nativa.
