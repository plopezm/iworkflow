# btw: pregunta sobre una tarea sin tocar su conversación

> 🇬🇧 [English version](../btw.md) · [← README](../../README.es.md)

Una pregunta **btw** pregunta por el contexto de una tarea («¿por qué cambiaste este fichero?») sin añadir nada a la conversación del agente. La respuesta sale de una bifurcación de solo lectura de la sesión de la tarea. El agente nunca ve tu pregunta, y la bifurcación no se guarda.

Cada pregunta y su respuesta se guardan con su tarea, así que puedes volver a leerlas en **Acciones → Preguntas btw**.

> **btw funciona en los runtimes `claude`, `pi` y `gentle-shell`.** `cursor` y `agy` no ofrecen btw en el composer, y tampoco el modo terminal. Una tarea conserva sus preguntas listadas al finalizarla o mezclarla; descartarla, restablecerla o empezar una sesión nueva las borra.

## Ruta rápida

1. Abre una tarea que ejecute `claude`, `pi` o `gentle-shell`, en modo **Chat**. Una tarea que no nombra agente ejecuta el agente por defecto, y ofrece btw cuando ese agente lo ofrece.
2. Empieza una pregunta btw escribiendo `/btw ` solo al principio de la caja de mensaje, o con `Alt`+`B`. El composer no tiene botón para ello.
3. Escribe la pregunta y pulsa `Enter`. La respuesta aparece en un hilo discontinuo debajo de la transcripción.
4. Pulsa `Esc` (o **Salir**) para salir del modo btw. El hilo se descarta; la pregunta se queda en la lista.
5. Para volver a leer tus preguntas, abre **Acciones → Preguntas btw**. Cada pregunta es una tarjeta con su estado (*Respondiendo*, *Respondida* o *Fallida*). Pulsa una tarjeta para abrir su respuesta en una pestaña propia.

## Detalles

| Tema | Qué pasa |
|---|---|
| Entrada | `/btw ` escrito al principio de la caja de mensaje (lo que sigue pasa al campo btw), o `Alt`+`B`. El composer no tiene botón **/btw** |
| Preguntar | `Enter` envía. `Shift`+`Enter` añade una línea. Las preguntas vacías se rechazan; el límite es de 4000 caracteres |
| Seguimientos | Cada pregunta vuelve a bifurcar la sesión con las preguntas ya respondidas del hilo como contexto: las últimas 6, con las respuestas recortadas a 2000 caracteres. Las respuestas fallidas no se envían como contexto |
| Salir | `Esc` o **Salir** sale del modo btw y descarta el hilo; el foco vuelve a la caja de mensaje. Si el menú `/` o `@` del composer está abierto, el primer `Esc` cierra el menú |
| Descartar | **✕** en la cabecera del hilo descarta el hilo y detiene la respuesta que siga escribiéndose. La pregunta se queda en la lista; una respuesta detenida figura como fallida |
| Copiar | **Copiar** copia la última respuesta al portapapeles |
| Enviar al agente… | Copia la última respuesta en la caja de mensaje principal para que la revises, y luego sale del modo btw (el hilo se descarta). Nunca envía el mensaje: lo envías tú |
| Lista de preguntas | **Acciones → Preguntas btw** abre la lista de la tarea como pestaña del panel, de la más reciente a la más antigua. La entrada muestra cuántas respuestas se están escribiendo |
| Preguntar desde la lista | La caja sobre la lista pregunta igual que el composer: `Enter` pregunta, y una pregunta aceptada vacía la caja. Una pregunta rechazada conserva su texto y dice por qué |
| Preguntas desde el composer | Una pregunta hecha desde el composer aparece en la lista y en el contador de la entrada en el acto, sin recargar |
| Preguntas desde otra pestaña | Una pregunta hecha desde otra pestaña del navegador de la misma tarea aparece en una lista abierta y en el contador de la entrada, sin recargar |
| Tarea reiniciada a pendiente | Borra las preguntas de la tarea, igual que descartarla o empezar una sesión nueva: no se conserva nada. Una tarea en pendientes no pregunta nada ni ofrece la lista hasta que vuelva a empezar |
| Agente ocupado | Funciona mientras el agente trabaja. Una respuesta a la vez: mientras una respuesta se está escribiendo, una pregunta nueva se rechaza hasta que termine |
| Aislamiento | En `claude` la bifurcación se ejecuta con tus hooks y comandos de Claude desactivados; en `pi` y `gentle-shell` corre con `-ne -ns` (ver Extensiones de pi). En ambos casos, lo que preguntas no lo registran los hooks de memoria, telemetría ni revisión. **Tus hooks de guarda tampoco se aplican a la bifurcación**: un hook que bloquea o filtra herramientas no se ejecuta allí. La garantía de solo lectura es la lista de herramientas (Read, Grep, Glob; o read, grep, find y ls en `pi` y `gentle-shell`), no tus hooks |
| Tokens | El pie muestra `Solo lectura · N tokens aparte` cuando el agente informa de su uso (`claude`, `pi` o `gentle-shell`). Estos tokens no se suman a la conversación de la tarea |
| Móvil | El hilo y los controles btw miden al menos 44 px. Escribe `/btw ` en la caja de mensaje: es la única entrada del composer allí, y `Alt`+`B` necesita teclado. La caja de preguntas de **Acciones → Preguntas btw** también sirve |

## Límites

| Límite | Comportamiento |
|---|---|
| Herramientas | `claude`: solo Read, Grep y Glob. `pi` y `gentle-shell`: solo read, grep, find y ls. La bifurcación no puede editar ficheros ni ejecutar comandos que escriban, y no tiene servidores MCP |
| Sesión | La bifurcación reanuda la sesión de Claude que informó el agente principal de la tarea (su id, guardado con la tarea), así que otra sesión de Claude ejecutada en la misma carpeta no cambia la respuesta. **Sesión nueva** y el arranque marcan la sesión como pendiente: hasta que el nuevo agente informe de su propia sesión, las preguntas se rechazan, así que nunca se bifurca la sesión anterior. Un cambio de sesión (por ejemplo tras una compactación) se sigue en cuanto el agente lo informa. Un id guardado que Claude ya no tiene se olvida, y la pregunta se responde con la sesión más reciente de la carpeta. Una sesión que no se puede leer rechaza la pregunta. Una tarea que nunca ha informado de una sesión (arrancada antes de esta versión) bifurca la sesión de Claude más reciente de su carpeta, como antes (solo `claude`). En `pi` y `gentle-shell` la sesión es el fichero de sesión que pi informa al arrancar la tarea. Los respaldos de Claude no se aplican a ellos: un fichero de sesión que no existe (pi lo escribe tras el primer mensaje, o se ha borrado) rechaza la pregunta, y la sesión se conserva, así que la pregunta se responde cuando el fichero exista. Una tarea sin sesión informada también se rechaza, porque `pi` no puede listar las sesiones de una carpeta |
| Hilo | El hilo (el contexto de los seguimientos del composer) se guarda en la memoria del servidor. Nada de él se escribe en los eventos de la tarea |
| El hilo se pierde al | Descartar el hilo, salir del modo btw, terminar la tarea (finalizada, mezclada, descartada, reiniciada o borrada) o reiniciar el servidor. Una pregunta sobre una tarea terminada se rechaza |
| Preguntas y respuestas | Se guardan en la base de datos con su tarea. Sobreviven al hilo, a un reinicio y a que la tarea se finalice o se mezcle. **Descartar la tarea, restablecerla a pendientes o empezar una sesión nueva las borra**, igual que borrar la tarea, borrar las tareas de un workspace o depurar las tareas mezcladas. Una pregunta cuya respuesta sigue escribiéndose se detiene antes de borrar, y las listas abiertas se refrescan |
| Interrumpida por un reinicio | Una pregunta cuya respuesta seguía escribiéndose al reiniciar el servidor figura como fallida: *la respuesta fue interrumpida por un reinicio* |
| Sin iniciar | Una tarea que no ha arrancado no tiene sesión sobre la que preguntar: la pregunta se rechaza |
| Tarea sin agente nombrado | Ejecuta el agente por defecto, y ofrece btw cuando el agente con el que se lanzó lo ofrece. Una tarea que nunca se ha lanzado, o que corre en terminal, no ofrece ninguno |
| Otros runtimes | `cursor` y `agy` no ofrecen btw en el composer, y tampoco el modo terminal. La lista de una tarea que ejecutó `claude`, `pi` o `gentle-shell` sigue consultable |
| Extensiones de pi | Una bifurcación de `pi` o `gentle-shell` corre con `-ne -ns`: ninguna de tus extensiones se ejecuta en ella, así que sus hooks de guarda y las demás extensiones no se ejecutan, y ellas no registran nada de lo que hace. Solo carga la extensión del proveedor de la sesión, y solo cuando ese proveedor viene de un paquete (`claude-bridge`, de `pi-claude-bridge` en la carpeta del agente). Los proveedores integrados no cargan ninguna. `IWF_PI_BTW_EXTENSIONS` sustituye esa elección |

## Checklist

- [ ] Sé empezar una pregunta escribiendo `/btw ` en la caja de mensaje, o con `Alt`+`B`.
- [ ] Sé que `Enter` pregunta y que `Shift`+`Enter` añade una línea.
- [ ] Sé que ✕, **Salir** y el fin de la tarea pierden el hilo, pero no las preguntas de **Acciones → Preguntas btw**.
- [ ] Sé que borrar la tarea borra también sus preguntas, y que descartarla, restablecerla o empezar una sesión nueva también las borra.
- [ ] Sé que **Enviar al agente…** solo rellena la caja de mensaje; el envío sigue siendo tuyo.

## Siguiente paso

Consulta en [Modos del agente: Chat y Terminal](agent-modes.md) en qué se diferencian los modos, o qué capacidades tiene cada runtime en [Configuración → Runtimes de agente](configuration.md#runtimes-de-agente).
