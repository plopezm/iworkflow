# btw: pregunta sobre una tarea sin tocar su conversación

> 🇬🇧 [English version](../btw.md) · [← README](../../README.es.md)

Una pregunta **btw** pregunta por el contexto de una tarea («¿por qué cambiaste este fichero?») sin añadir nada a la conversación del agente. La respuesta sale de una bifurcación de solo lectura de la sesión de la tarea. El agente nunca ve tu pregunta, y la bifurcación no se guarda.

> **Por ahora solo el runtime `claude` admite btw.** Los demás runtimes no muestran la entrada.

## Ruta rápida

1. Abre una tarea que ejecute `claude`, en modo **Chat**.
2. Empieza una pregunta btw con **/btw** en el composer, con `Alt`+`B`, o escribiendo `/btw ` al principio de la caja de mensaje.
3. Escribe la pregunta y pulsa `Enter`. La respuesta aparece en un hilo discontinuo debajo de la transcripción.
4. Pulsa `Esc` (o **Salir**) para salir del modo btw. El hilo se descarta.

## Detalles

| Tema | Qué pasa |
|---|---|
| Entrada | El botón **/btw**, `Alt`+`B`, o `/btw ` seguido de texto en la caja de mensaje (lo que sigue a `/btw ` pasa al campo btw) |
| Preguntar | `Enter` envía. `Shift`+`Enter` añade una línea. Las preguntas vacías se rechazan; el límite es de 4000 caracteres |
| Seguimientos | Cada pregunta vuelve a bifurcar la sesión con las preguntas ya respondidas del hilo como contexto: las últimas 6, con las respuestas recortadas a 2000 caracteres. Las respuestas fallidas no se envían como contexto |
| Salir | `Esc` o **Salir** sale del modo btw y descarta el hilo. Si el menú `/` o `@` del composer está abierto, el primer `Esc` cierra el menú |
| Descartar | **✕** en la cabecera del hilo descarta el hilo y detiene la respuesta que siga escribiéndose |
| Copiar | **Copiar** copia la última respuesta al portapapeles |
| Enviar al agente… | Copia la última respuesta en la caja de mensaje principal para que la revises, y luego sale del modo btw (el hilo se descarta). Nunca envía el mensaje: lo envías tú |
| Agente ocupado | Funciona mientras el agente trabaja. Una respuesta a la vez: mientras una respuesta se está escribiendo, una pregunta nueva se rechaza hasta que termine |
| Aislamiento | La bifurcación se ejecuta con tus hooks y comandos de Claude desactivados, así que lo que preguntas no lo registran los hooks de memoria, telemetría ni revisión |
| Tokens | El pie muestra `Solo lectura · N tokens aparte` cuando Claude informa de su uso. Estos tokens no se suman a la conversación de la tarea |
| Móvil | El hilo y los controles btw miden al menos 44 px. Usa el botón **/btw**: `Alt`+`B` necesita teclado |

## Límites

| Límite | Comportamiento |
|---|---|
| Herramientas | Solo Read, Grep y Glob. La bifurcación no puede editar ficheros ni ejecutar comandos que escriban, y no tiene servidores MCP |
| Memoria | Se guarda en la memoria del servidor. No se escribe nada en la base de datos ni en los eventos de la tarea |
| Se pierde al | Descartar el hilo, salir del modo btw, terminar la tarea (finalizada, mezclada, descartada, reiniciada o borrada) o reiniciar el servidor. Una pregunta sobre una tarea terminada se rechaza |
| Sin iniciar | Una tarea que no ha arrancado no tiene sesión sobre la que preguntar: la pregunta se rechaza |
| Otros runtimes | `gentle-shell`, `pi`, `cursor`, `agy` y el modo terminal ocultan la entrada |

## Checklist

- [ ] Sé empezar una pregunta con el botón **/btw**, con `Alt`+`B` o con `/btw `.
- [ ] Sé que `Enter` pregunta y que `Shift`+`Enter` añade una línea.
- [ ] Sé que ✕, **Salir**, el fin de la tarea y reiniciar el servidor pierden el hilo.
- [ ] Sé que **Enviar al agente…** solo rellena la caja de mensaje; el envío sigue siendo tuyo.

## Siguiente paso

Consulta en [Modos del agente: Chat y Terminal](agent-modes.md) en qué se diferencian los modos, o qué capacidades tiene cada runtime en [Configuración → Runtimes de agente](configuration.md#runtimes-de-agente).
