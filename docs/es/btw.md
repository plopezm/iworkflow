# btw: pregunta por una tarea sin tocar su conversación

> 🇬🇧 [English version](../btw.md) · [← README](../../README.es.md)

Una pregunta **btw** pregunta por el contexto de una tarea («¿por qué cambiaste este fichero?») sin añadir nada a la conversación del agente. La respuesta sale de una bifurcación de solo lectura de la sesión de la tarea. El agente nunca ve tu pregunta, y la bifurcación no se guarda.

Cada pregunta btw se abre en **su propia ventana**, una pestaña del panel. Una ventana es una **conversación**: puedes seguir preguntando en ella, y cada seguimiento y su respuesta aparecen debajo, en la misma ventana. Las preguntas y sus respuestas se guardan con su tarea, así que puedes releerlas en **Acciones → Preguntas btw**, también después de reiniciar el servidor.

> **btw funciona con los runtimes `claude`, `pi` y `gentle-shell`.** `cursor` y `agy` no ofrecen btw en el compositor, y tampoco el modo terminal. Una tarea mantiene sus conversaciones listadas al terminar o fusionarse; descartarla, reiniciarla o empezar una sesión nueva las borra.

## Camino rápido

1. Abre una tarea que ejecute `claude`, `pi` o `gentle-shell`, en modo **Chat**. Una tarea que no nombra agente ejecuta el predeterminado, y ofrece btw cuando ese agente lo ofrece.
2. Empieza una pregunta btw escribiendo `/btw ` solo al principio del cuadro de mensaje, o con `Alt`+`B`. El compositor no tiene botón para ello.
3. Escribe la pregunta y pulsa `Enter`. La pregunta se abre en su propia ventana, y la respuesta se escribe en ella.
4. Para seguir preguntando, escribe en la caja de abajo de la ventana y pulsa `Enter`. El seguimiento y su respuesta aparecen debajo de los turnos anteriores de la misma ventana.
5. Pulsa `Esc` (o **Salir**) para salir del modo btw. Salir no cancela nada: las respuestas siguen en sus ventanas.
6. Para releer tus conversaciones, abre **Acciones → Preguntas btw**. Cada conversación es una tarjeta con su primera pregunta y el estado de su turno más reciente (*Respondiendo*, *Respondida* o *Fallida*). Pulsa una tarjeta para abrir su ventana.

## Detalles

| Tema | Qué ocurre |
|---|---|
| Entrada | `/btw ` escrito al principio del cuadro de mensaje (el texto que sigue pasa al campo btw), o `Alt`+`B`. El compositor no tiene botón **/btw** |
| Preguntar | `Enter` envía. `Shift`+`Enter` añade una línea. Las preguntas vacías se rechazan; el límite es de 4000 caracteres. Una pregunta aceptada empieza una conversación nueva con su propia ventana |
| Ventana | Una ventana por conversación, con el nombre de su primera pregunta. Sus turnos aparecen del más antiguo al más nuevo. La ventana conserva la misma dirección mientras viva la conversación |
| Seguimientos | La caja de abajo de una ventana pregunta un seguimiento en esa conversación. Su respuesta aparece debajo de los turnos anteriores de la ventana. Solo se ofrece la caja de una ventana cuya tarea admite preguntas btw |
| Contexto | Un seguimiento bifurca la sesión con los turnos respondidos de su propia conversación, leídos del almacenamiento: los últimos 6, con las respuestas cortadas a 2000 caracteres. Una pregunta que empieza una conversación no lleva turnos anteriores, y ningún turno de otra conversación llega a su bifurcación. Los turnos fallidos no se envían como contexto |
| Salir | `Esc` o **Salir** sale del modo btw; el foco vuelve al cuadro de mensaje. Si el menú `/` o `@` del compositor está abierto, el primer `Esc` lo cierra |
| Rechazos | Una pregunta rechazada (ocupada, sin sesión, demasiado larga, etc.) muestra su motivo en la ventana, debajo de la caja, y conserva el texto que escribiste. No se guarda ni se bifurca nada por ella |
| Lista de preguntas | **Acciones → Preguntas btw** abre la lista de la tarea como una pestaña del panel, con una tarjeta por conversación, de la más reciente a la más antigua. La entrada muestra cuántas respuestas se están escribiendo |
| Preguntar desde la lista | La caja sobre la lista pregunta una conversación nueva, igual que el compositor. `Enter` pregunta, y una pregunta aceptada vacía la caja. Una pregunta rechazada conserva su texto y dice por qué |
| Preguntas desde otra pestaña | Una pregunta hecha desde otra pestaña del navegador de la misma tarea aparece en una lista abierta y en el contador de la entrada, sin recargar |
| Actualizaciones en vivo | Una ventana se refresca mientras su respuesta se escribe, y el texto que escribes en su caja no se toca con el refresco |
| Volver a backlog | Borra las conversaciones de la tarea, como lo hacen descartar y una sesión nueva: no queda nada. Una tarea en backlog no pregunta nada ni ofrece lista hasta que vuelve a arrancar |
| Agente ocupado | Funciona mientras el agente se ejecuta. Una respuesta a la vez por tarea: mientras una se escribe, una pregunta o seguimiento nuevo se rechaza hasta que termine |
| Aislamiento | En `claude` la bifurcación se ejecuta con tus hooks y comandos de barra de Claude desactivados; en `pi` y `gentle-shell` con `-ne -ns` (ver Extensiones de pi). En ambos casos, lo que preguntas no lo registran la memoria, la telemetría ni los hooks de revisión. **Tus hooks de guardia tampoco se aplican a la bifurcación**: un hook que bloquea herramientas no se ejecuta allí. La garantía de solo lectura es la lista de herramientas (Read, Grep, Glob; o read, grep, find y ls en `pi` y `gentle-shell`), no tus hooks |
| Uso de tokens | El pie muestra `Solo lectura · N tokens aparte` cuando el agente informa del uso (`claude`, `pi` o `gentle-shell`). Estos tokens no se suman a la conversación de la tarea |
| Móviles | Los controles btw miden al menos 44 px. Escribe `/btw ` en el cuadro de mensaje: es la única entrada del compositor allí, y `Alt`+`B` necesita teclado. La caja de **Acciones → Preguntas btw** y la de cada ventana también funcionan |

## Límites

| Límite | Comportamiento |
|---|---|
| Herramientas | `claude`: solo Read, Grep y Glob. `pi` y `gentle-shell`: solo read, grep, find y ls. La bifurcación no puede editar ficheros ni ejecutar comandos que escriban, y no tiene servidores MCP |
| Sesión | La bifurcación reanuda la sesión de Claude que el agente principal de la tarea informó (su identificador de sesión, guardado con la tarea), así que otra sesión de Claude en la misma carpeta no cambia la respuesta. **Sesión nueva** y el arranque marcan la sesión como pendiente: hasta que el nuevo agente informe la suya, las preguntas se rechazan, y así nunca se bifurca la sesión antigua. Un cambio de sesión (por ejemplo tras una compactación) se sigue en cuanto el agente lo informa. Una sesión guardada que Claude ya no tiene se olvida, y la pregunta se responde desde la última sesión de Claude de la carpeta. Una sesión que no se puede leer rechaza la pregunta. Una tarea que nunca informó una sesión (empezada antes de esta versión) bifurca la última sesión de Claude de su carpeta, como antes (solo `claude`). En `pi` y `gentle-shell` la sesión es el fichero de sesión que pi informa al arrancar la tarea. Los respaldos de Claude no se aplican a ellos: un fichero de sesión que no existe (pi lo escribe tras el primer mensaje, o se borró) rechaza la pregunta, y la sesión se conserva, así que la pregunta se responde cuando el fichero exista. Una tarea sin sesión informada también se rechaza, porque `pi` no puede listar las sesiones de una carpeta |
| Conversaciones | Guardadas en la base de datos con su tarea: cada turno (pregunta, respuesta o fallo) se guarda al preguntarse y al terminar. Sobreviven a un reinicio y a que la tarea termine o se fusione. Un seguimiento tras un reinicio lleva el mismo contexto que antes, porque se lee del almacenamiento. **Descartar la tarea, volverla a backlog o empezar una sesión nueva las borra**, y también las borra eliminar la tarea, eliminar las tareas de un espacio de trabajo o podar las tareas fusionadas. Una pregunta que aún se responde se detiene antes de borrar sus conversaciones, y una lista abierta se refresca |
| Interrumpida por un reinicio | Un turno cuya respuesta seguía escribiéndose al reiniciar el servidor aparece como fallido: *la respuesta se interrumpió al reiniciar la aplicación* |
| No iniciada | Una tarea que no ha empezado no tiene sesión sobre la que preguntar: la pregunta se rechaza |
| Tarea terminada | Una tarea terminada, fusionada o descartada conserva sus conversaciones para leerlas, pero no pregunta nada nuevo |
| Tarea sin agente nombrado | Ejecuta el agente predeterminado, y ofrece btw cuando lo ofrece el agente con el que se lanzó. Una tarea nunca iniciada, o ejecutada en terminal, no ofrece ninguno |
| Otros runtimes | `cursor` y `agy` no ofrecen btw en el compositor, y tampoco el modo terminal. Las conversaciones de una tarea que ejecutó `claude`, `pi` o `gentle-shell` siguen consultables |
| Extensiones de pi | Una bifurcación de `pi` o `gentle-shell` se ejecuta con `-ne -ns`: ninguna de tus extensiones se ejecuta en ella, así que sus hooks de guardia y demás extensiones tampoco, y no registran nada de lo que hace. Solo carga la extensión del proveedor de la sesión, y solo cuando ese proveedor viene de un paquete (`claude-bridge`, de `pi-claude-bridge` en la carpeta del agente). Los proveedores integrados no cargan ninguna. `IWF_PI_BTW_EXTENSIONS` sustituye esa elección |

## Lista de comprobación

- [ ] Puedo empezar una pregunta escribiendo `/btw ` en el cuadro de mensaje, o con `Alt`+`B`.
- [ ] Sé que cada pregunta se abre en su propia ventana, y que su caja pregunta seguimientos en la misma ventana.
- [ ] Sé que una pregunta nueva desde el compositor o la lista empieza una conversación nueva, sin contexto anterior.
- [ ] Sé que las conversaciones sobreviven a un reinicio, y que descartar, reiniciar o empezar una sesión nueva las borra, y también borra la tarea.

## Siguiente paso

Aprende en qué se diferencian los modos en [Modos del agente: Chat y Terminal](agent-modes.md), o mira qué runtimes admiten cada capacidad en [Configuración → Runtimes de agente](configuration.md#runtimes-de-agente).
