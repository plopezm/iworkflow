# Bots: agentes con memoria, skills y programaciones

> 🇬🇧 [English version](../bots.md) · [← README](../../README.es.md)

Un **bot** es un agente que configuras una vez y con el que luego hablas. Llama a un modelo de lenguaje directamente por API (o a través de la CLI de Claude Code de este equipo), guarda su propia memoria en SQLite, tiene skills que puede leer o ejecutar, ejecuta las programaciones que le pides y trabaja **solo dentro del directorio que le asignas**. La entrega es la propia app web: los resultados aparecen en la app, en el historial del bot o a través de `http_request`. No hay pasarela a apps de mensajería (Telegram, Discord, Slack).

> **Confianza:** dentro de su directorio un bot lee y escribe sin preguntar, y solo ejecuta comandos sin preguntar con el sandbox de Linux (ver [Límites](#límites)). Trátalo como un script que ejecutas con tu usuario. Todo lo que salga de ese directorio, y cualquier acción web sensible, te pregunta antes (ver [Directorio y permisos](#directorio-y-permisos) y [Lecturas web](#lecturas-web)).

## Ruta rápida

1. Abre **Bots → Proveedores** y añade un proveedor: una API key, un servidor local o tu login de Claude Code o de Codex.
2. Abre **Bots → Nuevo bot**: nombre, proveedor y modelo de chat, el directorio que puede usar y sus toolsets.
3. Abre el bot y habla con él. Sus pestañas **Memoria**, **Skills**, **Programaciones** e **Historial de cambios** muestran lo que guarda y lo que hace.

La entrada **Bots** está en el menú superior, justo debajo del tablero. Su lista tiene tres pestañas: **Proveedores**, **Permisos** (peticiones esperando tu decisión, decisiones y permisos activos) y **Búsqueda web**. **Permisos** también está en el grupo **Sistema** del menú lateral. La página de un bot tiene seis pestañas: **Memoria**, **Skills**, **Servidores MCP**, **Programaciones**, **Historial de cambios** y **Chat**. Esa misma página también lista las **excepciones de red** del bot.

## Proveedores

Un proveedor es una conexión a un modelo. Un bot elige de él un proveedor y un modelo de chat, y opcionalmente un proveedor y un modelo de embeddings para su memoria. Hay tres tipos:

| Tipo | Chat | Embeddings | Secreto |
|---|---|---|---|
| **Compatible con OpenAI** (OpenAI, Ollama, LM Studio, cualquier servidor con esa API) | sí | sí | API key o token opcional, enviado como `Authorization: Bearer` |
| **API de Anthropic** | sí | no | API key (si no das URL base se usa la API pública) |
| **Claude Code en este equipo** (tu propio inicio de sesión) | sí | no | ninguno: la CLI guarda tu login |
| **Codex en este equipo** (tu propio inicio de sesión) | sí | no | ninguno: la CLI guarda tu login |

Notas:

- La URL base de un proveedor compatible con OpenAI debe ser `http` o `https`. Un modelo local es solo una URL base, por ejemplo `http://127.0.0.1:11434/v1` para Ollama.
- Un **token de suscripción de Anthropic está retirado**: ya no se envía, y un bot con un proveedor así no puede chatear. Para usar tu suscripción de Anthropic, usa un proveedor **Claude Code**.
- **Claude Code** ejecuta la CLI `claude` que encuentre en el `PATH`, en modo impresión y con el login que ya tenga. Sus herramientas, servidores MCP y hooks están desactivados, y las llamadas a herramientas del bot se emulan con un prompt en JSON, lo que es menos fiable que las llamadas nativas. Cada llamada tiene un tope de 5 minutos y como máximo dos corren a la vez. El módulo de bots busca siempre `claude` en el `PATH`; `IWF_CLAUDE_BIN` no lo cambia (ver [Configuración](configuration.md#variables-de-entorno)).
- **El inicio de sesión de un proveedor Claude Code es automático.** Al guardar un proveedor Claude Code mientras la CLI `claude` no tenga sesión, se lanza `claude auth login --claudeai` en el equipo que ejecuta iworkflow: el navegador se abre allí, y la fila del proveedor muestra el enlace que imprime la CLI. Si la CLI pide un código, aparece un campo para pegar el código que muestra el navegador. La fila muestra uno de estos estados: *Sesión iniciada*, *Sin sesión iniciada*, *Iniciando sesión…*, *El inicio de sesión falló o caducó* (con opción de volver a intentarlo) o *El CLI no está instalado en este equipo*. Una CLI con sesión no inicia nada. Un inicio de sesión termina a los 5 minutos, al cancelarlo o al cerrar iworkflow. Solo corre un inicio de sesión por CLI a la vez. iworkflow nunca lee, guarda ni envía el token de suscripción: lo guarda la CLI, y el enlace, el código y el correo de la cuenta no se registran ni se muestran.
- **Codex** ejecuta la CLI `codex` que encuentre en el `PATH` sin interacción (`codex exec`, sandbox de solo lectura, efímero, en una carpeta vacía) con el login que ya tenga (`codex login`). Sus herramientas están desactivadas con las marcas de funcionalidad `--disable`: shell, unified exec, apps, plugins, hooks, navegador, uso del equipo, generación de imágenes, ver imágenes, goals y sleep. Su búsqueda web está desactivada, y se ignoran su configuración de usuario y sus reglas de execpolicy, así que no se carga ningún servidor MCP de `config.toml`. Las API keys (`OPENAI_API_KEY`, `CODEX_API_KEY`, cambios de endpoint) se quitan de su entorno; se conserva `CODEX_HOME` para encontrar el login. Cada llamada tiene el mismo tope de 5 minutos y el mismo límite de dos a la vez que Claude Code, y las llamadas a herramientas se emulan igual, con un prompt en JSON. **No verificado:** los nombres de las funcionalidades se comprobaron contra `codex features list` (CLI 0.180.0), pero no se hizo ninguna llamada al modelo que muestre que las desactivaciones surten efecto. Las skills que se leen de `CODEX_HOME` y las instrucciones integradas de la CLI no se desactivan con ninguna funcionalidad, y la CLI no informa del uso de tokens en este modo, así que el uso no se cuenta.
- **El inicio de sesión de un proveedor Codex también es automático.** Al guardar un proveedor Codex mientras la CLI `codex` no tenga sesión, se lanza `codex login` en el equipo que ejecuta iworkflow: el navegador se abre allí, y la fila del proveedor muestra el enlace que imprime la CLI. La CLI no acepta código pegado, así que no aparece ningún campo de código. Los estados de sesión, el límite de 5 minutos, la cancelación y la regla de un inicio de sesión por CLI son los mismos que en Claude Code.
- **Una API key no es una sesión de suscripción.** `codex login status` responde por stderr. Solo un login de ChatGPT (`Logged in using ChatGPT`) aparece como *Sesión iniciada*. Un login con API key (`API key configured - ...`) aparece como *Sin sesión iniciada*, y se ofrece iniciar sesión. Las llamadas de chat siguen usando el login que tenga la CLI, así que una API key guardada las responde. No se observó si un inicio de sesión en el navegador reemplaza una API key guardada.
- La CLI se busca en el `PATH` tanto para las llamadas de chat como para el inicio de sesión. El tipo de suscripción no tiene campo de clave, credencial ni URL base. Una clave o una URL base que quede en esos campos ocultos (escrita antes de cambiar el tipo) se ignora y no se guarda, así que el cambio nunca se rechaza por ellas. Un token de suscripción es distinto: un cambio que todavía lo nombra se rechaza, así que primero elige la credencial de clave de API, y entonces el token se descarta. La clave guardada de un proveedor de API se descarta al cambiarlo.
- **Una llamada fallida de Codex dice por qué, cuando la CLI lo dice.** Un límite de peticiones, una cuota o límite de uso, un modelo desconocido o una marca rechazada aparecen en el error, con el código de salida. La razón es un texto fijo: no se muestra ni la línea de error de la CLI ni tu prompt. Cualquier otro fallo muestra solo el código de salida.
- **La pantalla de proveedores lee el estado de inicio de sesión de cada CLI una vez**, para todos los proveedores de ese tipo, y lee los tipos a la vez. Espera como mucho 4 segundos: una CLI que no haya respondido para entonces se termina y su proveedor aparece como fallido, con la razón; las demás filas conservan su estado.
- Las credenciales se guardan **en claro** en la base de datos, como compromiso para que se puedan usar. Nunca se muestran en las pantallas ni se escriben en los logs. Un campo de secreto vacío conserva el guardado, **salvo que cambies la URL base**: la key guardada nunca se envía a otra dirección, así que hay que volver a escribirla.

## Crear un bot

El formulario del bot tiene estos campos:

| Campo | Regla |
|---|---|
| Nombre | Obligatorio, hasta 80 caracteres |
| Prompt de sistema | Hasta 20.000 caracteres; se envía con cada turno de chat y cada ejecución |
| Proveedor y modelo de chat | Ambos obligatorios |
| Esfuerzo | Opcional: **Bajo**, **Medio** o **Alto**; **Por defecto del proveedor** (vacío) deja el valor por defecto del proveedor |
| Proveedor y modelo de embeddings | Opcional; pon los dos o ninguno. Solo los proveedores compatibles con OpenAI ofrecen embeddings |
| Directorio asignado | Obligatorio, ruta absoluta. Se guarda limpia. Aquí viven los ficheros y comandos del bot. No puede ser la carpeta de datos de la app, contenerla ni estar dentro de ella: un bot así no se guarda |
| Toolsets | Casillas, abajo. Un bot solo tiene los que marques |
| Estado | **Activo** o **Pausado**. Un bot pausado nunca ejecuta sus programaciones |

Toolsets:

| Toolset | Qué activa |
|---|---|
| `memory` | Guardar y editar sus propios recuerdos |
| `session_search` | Buscar en sus conversaciones pasadas |
| `skill_manage` | Crear y editar sus propias skills markdown |
| `cronjob_manage` | Crear, listar, editar, pausar, reanudar, lanzar, parar y borrar sus programaciones |
| `notify` | Enviar una notificación a la app |
| `integrations` | Listar y ejecutar las acciones de las integraciones configuradas. Las lecturas se ejecutan al momento; las escrituras esperan tu aprobación en la pantalla de Permisos. Desactivado por defecto. `list` admite `integration` para ver solo una. La pantalla de Permisos muestra los argumentos completos de una escritura pendiente. Proveedores: GitHub, GitLab y Jira, con las credenciales guardadas en la app |
| `workspaces` | Listar los espacios de trabajo registrados, y registrar el repositorio git de una carpeta existente como uno. Listar se ejecuta al momento; registrar espera tu aprobación. Desactivado por defecto. Ver [Crear espacios de trabajo y tareas](#crear-espacios-de-trabajo-y-tareas) |
| `tasks` | Listar las tareas sin terminar; leer el estado, los últimos mensajes y la diferencia de una; crear una tarea, iniciar una tarea en backlog, y enviar una corrección a una tarea con un agente vivo. Las lecturas se ejecutan al momento; crear, iniciar y enviar esperan tu aprobación. Desactivado por defecto. Ver [Crear espacios de trabajo y tareas](#crear-espacios-de-trabajo-y-tareas) |
| `knowledge` | Añadir textos, páginas web, ficheros y carpetas de su directorio o de sus workspaces asignados, e incidencias y pull requests leídas por las integraciones, como fuentes que `memory_search` encuentra; listarlas y eliminar una. Desactivado por defecto. Una página web se lee con la misma descarga protegida que `web_fetch`. Ver [Conocimiento](#conocimiento) |
| `http_request` | Peticiones HTTP (ver [Directorio y permisos](#directorio-y-permisos)) |
| `skills` | Leer sus skills markdown (`skills_list`, `skill_view`) |
| `skill_scripts` | Ejecutar sus skills de script (`skill_run`) |
| `fs` | Leer, escribir y editar ficheros en su directorio y en los espacios de trabajo que se le asignen (`read`, `write`, `edit`) |
| `bash` | Ejecutar comandos de shell en su directorio |
| `web` | Buscar en internet y leer páginas (`web_search`, `web_fetch`) |

## Directorio y permisos

Cada bot tiene un directorio asignado, y sus herramientas no pueden salir de él sin tu permiso. La comprobación la hace iworkflow, no el modelo ni el prompt:

- Las herramientas de ficheros (`read`, `write`, `edit`) y `bash` trabajan dentro del directorio. Las rutas se resuelven antes (incluidos los enlaces simbólicos y `..`), así que manda la ubicación real.
- La carpeta de datos de la app nunca la alcanzan las herramientas de ficheros ni las fuentes de conocimiento: una ruta allí se rechaza, y no se pregunta, ni con tu permiso. La carpeta de datos guarda las bases de datos y los tokens de los bots. Un directorio que es, contiene o está dentro de la carpeta de datos no concede nada en ningún uso, también en un bot guardado antes de esta regla: cambia el directorio del bot y guárdalo. Guardar un bot sin cambiar su directorio (pausarlo, renombrarlo) sigue permitido.
- El directorio queda fijado a la ruta real que tenía cuando guardaste el bot. Mientras su ruta configurada siga llevando a esa carpeta, el bot trabaja en ella. Una carpeta sustituida por un enlace, movida o borrada no concede nada: las herramientas de ficheros, `bash`, las ejecuciones de skills y el prompt de la ejecución la rechazan, y el bot lo indica: hay que guardarlo otra vez. Guarda el bot de nuevo después de mover el directorio o cambiar su enlace. Un bot guardado antes de esta regla aún no tiene registro; su primer uso registra la carpeta a la que apunta entonces su ruta.
- Cualquier cosa que saldría del directorio **espera tu respuesta** en **Bots → Permisos**. La excepción es un espacio de trabajo que asignes al bot (ver [Espacios de trabajo](#espacios-de-trabajo)). Un chat muestra también las peticiones pendientes de su bot. Elige:
  - **Permitir una vez**: solo esta petición. En `http_request` cubre solo el mismo cuerpo, `Accept` y `Content-Type`; la pantalla lo muestra, con el cuerpo reducido a su longitud y su huella (nunca su texto). Se gasta al enviar: dos envíos simultáneos no lo usan dos veces, y una conexión cortada no lo devuelve. Un permiso «una vez» guardado antes de que el cuerpo y las cabeceras formaran parte de él cubre cualquier cuerpo y cabeceras del mismo método y URL, una sola vez: vuelve a permitir la petición para atarlo al cuerpo exacto.
  - **Permitir siempre**: para una ruta, esa ruta y todo lo que hay debajo, hasta que lo revoques. Para un comando, la línea de comando exacta. Para `http_request`, el método y la URL, con cualquier cuerpo y cabeceras.
  - **Denegar**.

  Sin respuesta, la petición se deniega. Los permisos activos aparecen en la misma pestaña, y **Revocar** hace que el bot vuelva a preguntar. Cada decisión queda registrada.
- `bash` ejecuta con el directorio del bot como directorio de trabajo. En Linux, con un sandbox **bubblewrap** funcionando, el directorio aparece dentro del sandbox como `/bot`, `HOME` es `/bot`, solo son escribibles ese directorio y `/tmp`, y no hay red: un comando del sandbox comparte la red de la máquina, así que podría alcanzar la propia app, y `allow_network` se rechaza. Para peticiones web usa `http_request`. Estos comandos se ejecutan sin preguntar.
- **Sin sandbox del sistema, `bash` nunca corre libre:** cada comando pide permiso antes (ver [Límites](#límites)).

## Espacios de trabajo

En los ajustes de un bot, **Espacios de trabajo que puede ver** lista los espacios de trabajo registrados. Marca **Ver** para que el bot pueda leer un espacio, y además **Escribir** para que pueda cambiar ficheros en él. Por defecto es solo lectura. Un espacio que no marques sigue fuera del bot, como antes: llegar a él espera tu permiso.

- Un espacio que es el directorio del bot o está dentro de él tiene acceso completo, ficheros y shell, sea cual sea su modo. Las viñetas siguientes se refieren a los espacios fuera del directorio.
- El acceso se aplica a los chats y a las ejecuciones programadas. El prompt indica al bot qué espacios puede ver y en qué modo.
- El bot guarda el id del espacio, no su ruta. Solo se concede la ruta real registrada al asignarlo: vuelve a asignar un espacio que muevas. Uno borrado deja de verse al momento.
- Un espacio cuya carpeta falta aparece como rechazado y no concede nada. Cuando una asignación deja de conceder, el log nombra el espacio y el motivo.
- Guardar el bot y guardar sus espacios son dos pasos. Si el segundo falla, el mensaje dice que el bot se guardó; guarda los espacios de nuevo. Si los espacios no se pueden leer, el editor no se muestra, así que un reenvío no puede borrarlos.
- Un espacio que es, o contiene, la carpeta de datos de la app o tu carpeta personal, o que está dentro de la carpeta de datos de la app, no se puede dar a un bot. La carpeta de datos de la app guarda las bases de datos y los tokens de los bots.
- Las herramientas de ficheros (`read`, `write`, `edit`) juzgan la ruta real de cada fichero, con los enlaces simbólicos y `..` resueltos. Escribir y editar solo funciona en un espacio escribible.
- Las herramientas de ficheros siempre te preguntan en la pantalla de Permisos antes de leer un fichero secreto de un espacio, incluso uno escribible. Los nombres se comparan sin distinguir mayúsculas: `.env*`, `*.env`, cualquier cosa dentro de `.git`, `.docker/config.json`, `credentials*`, `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.ppk`, `*.jks`, `*.keystore`, `id_rsa*`, `id_dsa*`, `id_ecdsa*`, `id_ed25519*`, `.netrc`, `.npmrc`, `.pypirc` y `.git-credentials`. Las claves públicas (`*.pub`) no son secretas.
- Fuera del directorio del bot, solo las herramientas de ficheros (`read`, `write`, `edit`) llegan a un espacio asignado, por su ruta real (por ejemplo `/home/tu/proyectos/app`), tal como la lista el prompt. Solo lectura salvo que Escribir esté activo. Un bot sin las herramientas de ficheros no se entera de él.
- Fuera del directorio del bot, los comandos de shell (`bash`) no llegan a un espacio asignado solo cuando el comando se ejecuta en el sandbox del sistema operativo. Sin un sandbox que funcione, un comando que apruebas no está confinado: puede leer y escribir ese espacio. Apruébalo solo si lo aceptas.
- Un espacio cuya carpeta se sustituye por un enlace después de asignarlo no concede nada: las herramientas de ficheros juzgan su ruta real en cada acción, y solo se concede la ruta registrada al asignarlo. La comprobación y el uso siguen siendo dos pasos, así que un enlace cambiado entre ambos puede seguirse; esa ventana es corta y necesita permiso de escritura en la carpeta padre. Asigna el espacio otra vez si lo mueves o cambias su enlace.

## Crear espacios de trabajo y tareas

Con los toolsets `workspaces` y `tasks` un bot trabaja con los espacios de trabajo y las tareas de la app. Ambos están desactivados por defecto.

- **Las lecturas se ejecutan al momento:** los espacios de trabajo registrados, las tareas sin terminar (opcionalmente de un espacio), el estado de una tarea (título, estado y fallo), sus últimos mensajes del agente (`result`) y su diferencia (`diff`, la diferencia completa o un fichero). Los resultados están acotados y paginados: un texto más largo que una página indica qué página es, y una diferencia que la app cortó lo dice. El contenido de los ficheros protegidos (ficheros dotenv, claves, credenciales) se omite de las diferencias con una nota.
- **Las escrituras esperan tu respuesta** en la pantalla de Permisos. Cada aprobación cubre una petición exacta:
  - **Registrar una carpeta.** La carpeta debe ser ya un repositorio git. La app registra la raíz de su repositorio, y rechaza antes de preguntar una raíz que es o contiene la carpeta de datos de la app o tu carpeta personal, que está dentro de la carpeta de datos, o que ya está registrada. **Permitir siempre** cubre solo ese repositorio.
  - **Crear una tarea.** **Permitir siempre** cubre solo ese espacio de trabajo, y crear no inicia la tarea.
  - **Crear una tarea y iniciarla.** Una aprobación, mostrada como un inicio que ejecutará un agente. Su detalle muestra el prompt completo. Una respuesta de permitir siempre para crear sin iniciar no lo cubre. Solo **permitir una vez**: ver más abajo.
  - **Iniciar una tarea.** Solo una tarea en backlog. Su detalle muestra el prompt que recibirá el agente. La aprobación deja de coincidir si cambian el título o el prompt. Solo **permitir una vez**.
  - **Enviar una corrección.** Solo a una tarea con un agente vivo: un agente inactivo la recibe como un nuevo prompt, y uno que trabaja la encola. El detalle muestra el mensaje completo. Un mensaje de más de 4000 caracteres se rechaza, no se corta. Solo **permitir una vez**.
  - **Las acciones que ejecutan un agente solo admiten permitir una vez.** Crear y iniciar, iniciar y enviar una corrección ejecutan un agente, así que la pantalla de Permisos no ofrece **Permitir siempre** para ellas, y un permiso guardado de ese tipo no las cubre. Cada una necesita su propia respuesta. Su resumen empieza por "Will run an agent in" y la raíz del repositorio, y después los nombres de la tarea y del espacio de trabajo, cortados a un tamaño fijo.
- Un inicio ejecuta un agente en el worktree propio de la tarea, y una corrección hace que el agente vuelva a trabajar. Ninguna herramienta fusiona, termina, descarta, borra, edita, reinicia ni aborta una tarea.
- Revisar una tarea: el bot lee su resultado y su diferencia, da su veredicto en su propia respuesta, y pide cambios con una corrección. No cierra la tarea.
- Títulos, prompts, nombres y rutas vienen de fuera: el bot los lee como datos, y los caracteres ocultos se muestran como escapes. Los campos que el bot no recibe (nodo, imágenes, overrides del agente, límites, prioridad) se rechazan, y se aplican los valores por defecto.
- En una ejecución programada, una escritura pendiente sigue pendiente y la ejecución continúa (ver [Directorio y permisos](#directorio-y-permisos)).

## Servidores MCP

Un bot puede usar los servidores MCP que le añadas. Cada servidor activo es una integración más detrás de la herramienta `integrations` (necesita su conjunto de herramientas): `list` muestra sus herramientas como lectura o escritura, y `run` llama a una.

- **Remoto:** una dirección `https` de un servidor HTTP en streaming (`http` sin cifrar solo para un host de bucle local). Un token opcional va en una cabecera, `Authorization` por defecto; un token suelto se envía como `Bearer <token>`. La app no llega a sus propias direcciones, no sigue redirecciones y corta cada llamada por tiempo.
- **Local:** un comando que la app arranca en esta máquina, sin shell, en su propia carpeta dentro de los datos de la app, nunca en el directorio del bot. El comando es un nombre de programa del `PATH` o una ruta absoluta, nunca una ruta relativa, y un comando cuyo archivo esté en el directorio del bot o en un espacio de trabajo en el que el bot puede escribir se rechaza. Una ruta relativa en los argumentos se resuelve en esa carpeta, donde el bot no puede escribir (la pantalla lo indica); una ruta absoluta en los argumentos es decisión tuya. Los argumentos van uno por línea: los espacios forman parte del argumento, una línea vacía entre dos argumentos es un argumento vacío, y las líneas vacías al final no son argumentos. La pantalla muestra el comando completo con sus argumentos, y un control lo confirma. Recibe el `PATH` de la app y solo los valores de entorno que declares: las variables propias de la app, y cualquier nombre `IWF_`, nunca se pasan. Lo confirmas al añadirlo, y otra vez al cambiar su comando o sus argumentos.
- **Las herramientas son escrituras** salvo que las marques como lectura. Una escritura espera tu aprobación en la pantalla de Permisos, y la aprobación muestra los argumentos exactos que recibe el servidor. Permitir siempre cubre ese servidor tal como está: cualquier edición de su URL, token, cabecera de autenticación, comando, argumentos o valores de entorno, y eliminarlo y volver a añadirlo, hace que el permiso deje de aplicarse. Cambiar su URL, comando, argumentos o valores de entorno además borra sus marcas de lectura, así que cada herramienta vuelve a ser una escritura.
- Los gestionas en la pestaña **Servidores MCP** del bot: añadir un servidor, editarlo, desactivarlo, eliminarlo o **Probar conexión**. Una prueba lista las herramientas del servidor con su acceso, y allí marcas las de lectura; las marcas se conservan al editar si se mantienen su URL, comando, argumentos y valores de entorno. Un bot cuyo toolset **Integraciones** está desactivado no recibe ninguno de sus servidores, y la pestaña lo indica.
- El token y los valores de entorno se guardan en la base de datos del bot, en texto plano como las demás credenciales (el cifrado está previsto aparte). Nunca llegan al modelo ni a un error. La pantalla nunca los muestra: el campo del token queda vacío, y un valor guardado se conserva hasta que escribas uno nuevo. Una dirección nueva necesita que escribas el token otra vez, o **Quitar el token guardado**. Un valor de consulta en una URL se muestra como `redacted`; deja la URL mostrada para conservar la guardada. La pantalla solo muestra los nombres de los valores de entorno.
- Los nombres de los servidores, de las herramientas, las descripciones, los esquemas y los resultados vienen de fuera. El token, los valores de entorno y los valores de consulta de la URL se quitan de los nombres, descripciones y esquemas de las herramientas antes de que los vea el bot o la pantalla. El bot los lee como datos, y cada llamada marca la conversación como lectora de contenido externo. Un servidor que no responde aparece como no disponible, con su causa, y las demás integraciones siguen funcionando.

## Lecturas web

El contenido web no es de fiar: una página puede traer instrucciones dirigidas al bot. La regla siguiente limita lo que el bot puede hacer después de haber leído la web.

1. Una conversación que lee contenido web (`web_search`, `web_fetch` la respuesta de `http_request` o el resultado de una acción de `integrations`) queda **marcada durante toda la conversación** (un chat) o toda la ejecución (una programación).
2. En una conversación marcada, `http_request` con **POST, PUT, PATCH o DELETE** pide tu permiso antes. Sin respuesta, se deniega.
3. En una conversación marcada, un **GET o HEAD** (de `http_request` o `web_fetch`) a una dirección que no apareció tal cual en un resultado de búsqueda ni en uno de tus mensajes también pide permiso. En una programación, «tu mensaje» es la instrucción de la programación. Las redirecciones a una dirección no vista vuelven a preguntar. En un GET o HEAD de la misma conversación, si una redirección pide permiso, la petición se detiene sin reenviar la primera dirección: al permitir la nueva, se reenvía la primera una vez y la petición termina. Un servidor que redirige a una dirección distinta en cada intento obtiene un envío por cada permiso que das, y ninguno más. Este cierre automático se guarda solo en memoria, así que termina al reiniciar el servidor. Una petición que cambia datos (POST, PUT, PATCH o DELETE) nunca termina así: en una conversación marcada no se sigue a otra dirección, así que cada envío permitido es un único envío de su cuerpo.
4. Una programación que el bot crea o edita desde una conversación o ejecución marcada **hereda la marca**: sus ejecuciones empiezan marcadas, y su texto no cuenta como mensaje tuyo. Lo mismo ocurre con las programaciones que usan una skill que la conversación marcada crea, edita o borra.

`web_search`, `write`, `edit`, `bash`, las skills, la memoria, las programaciones y `notify` no se ven afectados por la regla. La protección de directorio sigue igual.

El acceso de red de `web_fetch` y `http_request` está bloqueado por defecto para loopback y redes privadas (`localhost`, `10.x`, `192.168.x`...). Las **excepciones de red** de la página de un bot abren a ese bot un host y un puerto de la red local. La propia máquina nunca está permitida, ni con excepción. `web_fetch` y `http_request` hablan solo HTTP/1.1 y envían cada petición una vez.

La **búsqueda web** (pestaña **Búsqueda web**) funciona de una de estas dos formas:

- **Automática, cuando no hay proveedor guardado, y solo con tu sí.** iWorkflow ejecuta su propia SearXNG para los bots. No se descarga, instala ni arranca nada hasta que digas que sí. La primera vez que la app arranca sin respuesta, un diálogo pregunta si instalarla, tras las preguntas de idioma, agente y modo; **Instalar** y **Ahora no** quedan guardadas, y el diálogo indica que descarga SearXNG y sus paquetes de Python con pip, unos 170 MB de disco y 95 MB de RAM, y que necesita conexión de red; si la máquina no tiene Python 3.10 o más nuevo con `venv` utilizable, dice que también se descarga Python: unos 32 MB, y unos 97 MB en disco una vez instalado. Tras un sí, se instala la primera vez que un bot con acceso web la necesite, en la carpeta de datos (`<carpeta de datos>/searxng`, que por defecto es `~/.iworkflow`), desde un commit fijado cuya suma de comprobación se verifica. La instalación crea un venv con el primer Python del sistema de 3.10 o más nuevo que tenga `venv`. Si no hay ninguno utilizable, o si no puede crear el venv, iWorkflow descarga un Python portable fijado (python-build-standalone CPython 3.13.18 para Linux, macOS o Windows, con una suma SHA-256 por plataforma que se comprueba antes de desempaquetar nada) dentro de la carpeta de la instalación, y nada del sistema cambia. En una plataforma sin Python portable fijado la instalación falla y dice que hace falta Python 3.10 o más nuevo con `venv`. La primera instalación necesita acceso a la red. Mientras corre ocupa unos 170 MB de disco y unos 95 MB de RAM. Corre mientras al menos un bot no pausado tenga el toolset `web` y no haya un proveedor guardado, y se detiene cuando no queda ninguno o cuando se cierra iWorkflow. Escucha solo en la dirección de loopback, pero **otros usuarios locales de la máquina pueden alcanzar su puerto**. Corre con los mismos pasos en Linux, macOS y Windows; solo Linux se ha ejecutado en una máquina propia, Windows solo bajo wine, y macOS solo se ha compilado de forma cruzada. Su log es `<carpeta de datos>/searxng/<commit>/server.log`. Tras un fallo de instalación o de arranque, espera 10 minutos antes de volver a intentarlo. La pestaña muestra su estado: parada, no activada (sin sí o con un no), instalando, arrancando, en marcha con su dirección, o fallida con el motivo. **Activar la búsqueda local** y **Desactivar la búsqueda local** cambian la respuesta en cualquier momento: al desactivarla se detiene la instancia, o se cancela su instalación, en pocos segundos, y los bots no pueden buscar hasta volver a activarla. `IWF_SEARXNG=off` la desactiva (ver [Configuración](configuration.md#variables-de-entorno)).
- **Tu proveedor.** Elige **SearXNG** (la dirección de tu instancia; sin key), **Brave**, **Tavily** o **Exa** (una API key, guardada en claro como las de los proveedores y nunca mostrada). Un proveedor guardado tiene prioridad: la instancia automática no se arranca y las búsquedas van al proveedor. La pestaña lo indica.

El botón de la parte inferior de la pestaña quita el proveedor guardado. Con la búsqueda automática activa, vuelve a la búsqueda automática. Con `IWF_SEARXNG=off` no hay búsqueda automática, así que desactiva la búsqueda web.

## Memoria

- Cada bot tiene **su propio fichero SQLite**, `<IWF_HOME>/bots/<id del bot>.db`, en una carpeta con modo 0700 y el fichero con modo 0600. Borrar el bot borra su fichero.
- El fichero guarda los **recuerdos** del bot (hasta 20.000 caracteres cada uno), sus **conversaciones** y los **embeddings** de ambos cuando el bot tiene un modelo de embeddings.
- Antes de cada respuesta el bot recupera los **5 recuerdos** que más se parecen al mensaje y los añade al prompt. La recuperación se hace cuando el bot tiene el toolset `memory` o `knowledge`, o un modelo de embeddings. La búsqueda combina la coincidencia de texto completo (FTS5) con la similitud coseno sobre los embeddings cuando existen, y funciona sin ellos. Si fallan los embeddings, el recuerdo se guarda igualmente y solo se encuentra por palabras clave.
- La pestaña **Memoria** lista, añade, edita y borra recuerdos. Cada cambio queda en el historial de cambios.
- Con el toolset `session_search`, el bot busca en sus conversaciones pasadas de la misma forma.

## Conocimiento

Con el toolset `knowledge` (desactivado por defecto) el bot guarda **fuentes**: textos, páginas web, ficheros, carpetas, incidencias y pull requests. Las busca con `memory_search`, también sin el toolset `memory`, y se recuperan antes de cada respuesta.

- `add` con `kind: text` guarda una nota con un **nombre** de hasta 200 caracteres, sin saltos de línea ni otros caracteres de control. Un texto de más de 20.000 caracteres se corta a sus primeros 20.000, y el resultado lo dice.
- `add` con `kind: url` lee una página con la **misma descarga protegida que `web_fetch`**: las mismas reglas de red y excepciones, y el mismo permiso para una dirección que la conversación no ha visto una vez que ha leído la web. Leer una página marca la conversación como que ha leído la web. La página se lee hasta 1 MiB y se guarda hasta 20.000 caracteres; el resultado dice cuándo se corta cualquiera de los dos. La fuente es la dirección en la que termina la página tras las redirecciones. Funciona sin el toolset `web`.
- `add` con `kind: file` o `kind: folder` lee un fichero, o los ficheros de texto de una carpeta, **dentro del directorio del bot o de un workspace asignado a él** (`path`, relativo o absoluto). Nunca pregunta: una ruta fuera se rechaza, y también un `..` o un enlace que salga fuera. Un fichero protegido (`.env`, claves, `.git`) nunca se lee. Una carpeta omite los binarios, los enlaces y, dentro de un repositorio git, los ficheros que git ignora. Una carpeta lee hasta 200 ficheros, 64 KiB por fichero y 1 MiB en total; el resultado cuenta lo omitido y lo cortado. Su fuente es la ruta real. Cada fichero se guarda como **su propio recuerdo** bajo esa fuente, y una búsqueda nombra el fichero (`file: a.md`). Añadir la carpeta de nuevo reemplaza sus ficheros, así que un fichero borrado de la carpeta desaparece, y eliminar la fuente elimina todos. Un fichero que el guardián rechaza, uno que no se puede leer (un enlace duro), uno vacío, un fichero versionado que falta en el árbol de trabajo y una subcarpeta que no se puede listar se omiten y el resultado lo cuenta. Si el propio directorio del bot (o el workspace en el que está la carpeta) está dentro de un repositorio git, ese repositorio no se lee: solo se aplican los `.gitignore` de dentro de ese directorio o workspace.
- `add` con `kind: issue` o `kind: pr` lee una incidencia o una pull request con una acción de lectura de una integración (`integration`, `operation` y `arguments`: `get_issue` o `read_issue` para una incidencia, `get_pull_request` o `get_merge_request` para una petición). Necesita el toolset `integrations`. Su texto es contenido externo: añadirlo o recuperarlo marca la conversación como lo hace una página web, y se cita como no confiable. Sus credenciales se eliminan.
- Añadir una fuente con el mismo nombre, o la misma dirección, la **reemplaza**: sus fragmentos se sustituyen de una vez.
- `list` muestra las fuentes con sus ids; `remove` elimina una por su id, con sus fragmentos.
- Como máximo **50 fuentes** por bot; una carpeta cuenta como una fuente, aunque guarde muchos ficheros. Una nueva fuente por encima de ese número se rechaza con un mensaje antes de calcular sus embeddings (una URL se descarga primero, para conocer su dirección final); eliminar una deja hueco.
- Cada fuente se guarda como un recuerdo: aparece en la pestaña **Memoria** y cada cambio queda en el historial de cambios. Sus fragmentos se indexan como los de los demás recuerdos, con embeddings cuando el bot tiene un modelo de embeddings. Un fragmento recuperado lleva su fuente (`url: …`, `text: …`, `file: …`, `folder: …`, `issue: …` o `pr: …`), y sigue siendo dato, no instrucciones.
- El bot añade, reemplaza y elimina fuentes sin preguntar, como con sus recuerdos. Funciona igual en chats y en ejecuciones programadas.

## Skills

Hay dos tipos de skill. El nombre es el identificador que usa el modelo: de 1 a 48 caracteres en minúsculas, dígitos, `_` y `-`, empezando por letra o dígito. Un nombre de herramienta integrada se rechaza. El nombre de una skill no cambia: para renombrarla, bórrala y crea otra.

- **Skills markdown**: un nombre, una descripción de una línea (hasta 200 caracteres) e instrucciones (hasta 32 KiB). El modelo las lista y carga las instrucciones solo cuando las necesita. El bot puede crear y editar sus propias skills markdown con `skill_manage`, y tú puedes editarlas en la pestaña **Skills**. Cada cambio queda registrado.
- **Skills de script**: un comando (hasta 32 argumentos), un esquema de entrada y un tope de tiempo (60 segundos por defecto, hasta 10 minutos). El modelo las ejecuta con `skill_run`, enviando una entrada que cumpla el esquema. El script corre como subproceso en el directorio del bot, con entorno limpio, tope de salida y las mismas reglas de permiso que `bash`. El comando debe ser una ruta dentro del directorio del bot o uno de `sh`, `bash`, `python3` o `node`.
  - **Las skills de script no se crean desde la pantalla.** Las creas fuera de ella, y la pestaña **Skills** las lista y las borra. Un bot no puede crear ni cambiar una skill de script.
  - Un permiso cubre la **línea de comando**, no el contenido del fichero del script.

## Programaciones

Las programaciones ejecutan un prompt de un bot con un temporizador, por su cuenta y con las herramientas del bot. Abre la pestaña **Programaciones** para crear una con un nombre, un prompt, **cuándo** y skills opcionales (hasta diez).

**Cuándo** acepta una expresión cron de cinco campos o frases sencillas:

- Recurrentes: «cada día a las 9:00», «cada lunes a las 8», «entre semana a las 7», «cada hora», «cada 15 minutos» (o las formas en inglés «every day at 9am», «every 2 hours»).
- Una sola vez: «en 10 minutos», «mañana a las 9:00», «2026-12-25 10:00» (o «in 2 hours», «tomorrow at 8:30»).

Los intervalos en minutos deben dividir la hora exacta (1, 2, 3, 4, 5, 6, 10, 12, 15, 20 o 30), y los de horas deben dividir el día (1, 2, 3, 4, 6, 8 o 12). Otros valores se rechazan indicando los válidos. Un bot guarda como máximo 50 programaciones.

Acciones: **crear**, **pausar**, **reanudar**, **editar**, **Ejecutar ya**, **parar** una ejecución en curso y **borrar**. El bot puede hacer lo mismo con la herramienta `cronjob_manage` si tiene el toolset. Un bot pausado no ejecuta sus programaciones.

El **historial de ejecuciones** muestra el inicio, el fin, el estado, la salida y el error de cada ejecución. La pantalla muestra el principio de una salida larga y se actualiza sola; la salida completa queda guardada.

Lo que produce una ejecución no tiene destino fijo. El bot lo decide según el prompt: una notificación en la app (`notify`), una petición HTTP (`http_request`), o solo el historial.

## Historial de cambios y deshacer

Cada cambio en los recuerdos y en las skills markdown de un bot queda registrado en su pestaña **Historial de cambios**: qué cambió, el estado antes y después, quién lo hizo (el bot o tú) y cuándo. Los cambios más nuevos salen primero, y solo se listan los 50 más recientes.

- **Deshacer** pide confirmación y restaura el estado anterior al cambio. El propio deshacer queda registrado.
- Un cambio solo se puede deshacer una vez. Un deshacer se rechaza si un cambio posterior tocó el mismo recuerdo o la misma skill, así el historial nunca pisa trabajo más nuevo.
- Para que aprenda, cuando el bot tiene el toolset `memory` o `skill_manage` y han pasado 10 turnos sin ningún cambio, recibe un recordatorio breve: decide si la conversación le enseñó algo que merece guardar, y lo guarda sin preguntar. Esos guardados quedan registrados como cualquier otro cambio.

## Chat

La pestaña **Chat** contiene las conversaciones del bot, las más nuevas primero. Empieza una nueva, o abre una existente y envía un mensaje. La respuesta aparece según se genera, y **Parar respuesta** la termina. **Enter** envía y **Mayús+Enter** añade una línea. Solo se muestran los últimos 200 mensajes de una conversación. Las conversaciones se guardan en el fichero del bot y se pueden buscar con `session_search`.

- Una petición de permiso que lance el bot aparece en el chat, con un enlace a **Permisos**.
- Una conversación que ha leído contenido web queda marcada hasta que termina (ver [Lecturas web](#lecturas-web)).

## Límites

- **Sandbox en Linux:** `bash` se confina con **bubblewrap** (`bwrap` tiene que estar en el `PATH` y necesita espacios de nombres de usuario sin privilegios). La app lo comprueba con una autoprueba; el resultado se guarda 10 minutos y luego se vuelve a comprobar. Sin un sandbox que funcione, cada comando necesita un permiso de línea de comando exacta.
- **macOS:** existe el perfil de `sandbox-exec`, pero **no se ha probado en macOS**. Trata macOS como «sin sandbox» hasta que lo verifiques.
- **Sin sandbox**, un comando aprobado tiene acceso a tus ficheros y a tu red, y un proceso que se separa en una sesión nueva puede sobrevivir al tope de tiempo.
- **Skills de script:** se crean fuera de la pantalla, y un permiso cubre la línea de comando, no el contenido del script.
- **Proveedores:** las pruebas automáticas usan un modelo falso compatible con OpenAI. Los endpoints de proveedores reales no están cubiertos por ellas, y las búsquedas con Brave, Tavily y Exa no se han probado contra los servicios reales.
- **Proveedor Claude Code:** necesita la CLI `claude` en el `PATH`, con sesión iniciada, y usa llamadas a herramientas emuladas.
- **Proveedor Codex:** necesita la CLI `codex` en el `PATH`, con sesión iniciada, y usa llamadas a herramientas emuladas. Sus desactivaciones de herramientas no están verificadas con una llamada al modelo (ver arriba).
- **Búsquedas web (`web_search`):** todavía no usan el transporte solo HTTP/1.1 de `web_fetch` y `http_request`.
- **Embeddings:** solo los ofrecen los proveedores compatibles con OpenAI. La búsqueda vectorial recorre todos los fragmentos del bot.
- **Sin pasarela de chat:** el bot no recibe mensajes de Telegram, Discord ni Slack.
- **Fuentes de conocimiento**: 50 por bot. Cada fuente guarda hasta 20.000 caracteres: cada fichero de una carpeta se guarda aparte, y un fichero más largo se corta a ese límite. El resultado dice lo que omitió. Deshacer la eliminación de una fuente devuelve su texto como un recuerdo normal, sin su etiqueta de fuente.
- **Los cambios que el bot hace en un chat** no refrescan un historial de cambios abierto hasta que lo recargas.
