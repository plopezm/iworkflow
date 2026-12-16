# Resúmenes de trabajo

> 🇬🇧 [English version](../summaries.md) · [← README](../../README.es.md)

La entrada **Resúmenes** de la barra lateral convierte las tareas de un periodo en un informe breve: de qué va cada tarea y, a grandes rasgos, qué se implementó, con un enlace a su incidencia de Jira o a su merge request. El informe se escribe en Markdown y se puede ver y descargar en PDF desde la misma página.

## Contenido

- [Generar un resumen](#generar-un-resumen)
- [Qué contiene cada entrada](#qué-contiene-cada-entrada)
- [Notas de una tarea](#notas-de-una-tarea)
- [Puntos clave](#puntos-clave)
- [Ver y descargar](#ver-y-descargar)
- [Dónde están los ficheros](#dónde-están-los-ficheros)
- [Límites](#límites)

## Generar un resumen

1. Abre **Resúmenes** en la barra lateral.
2. Elige dos fechas (empiezan en la semana actual, de lunes a viernes). Ambos días están incluidos. Una tarea pertenece al periodo si su **última actualización** cae dentro.
3. La página previsualiza lo que cubriría el informe, en dos secciones:
   - **Tareas hechas**: tareas integradas en su rama base.
   - **Tareas a medias**: tareas iniciadas sin estado final: en ejecución, esperando atención o revisión, en conflicto, fallidas, interrumpidas o detenidas por un límite de uso.

   El backlog (tareas nunca iniciadas) y las tareas descartadas no se incluyen.
4. Pulsa **Generar resumen**. Con el interruptor del bloque de resumen **desactivado** (por defecto), cada tarea se describe solo con su petición original: no interviene ninguna IA. Con el interruptor **activado**, cada tarea se describe con las notas que el agente escribió en su último mensaje si las tiene, y con su petición original si no. Al generar no se ejecuta ningún agente en ninguno de los dos casos, así que no gasta tokens. Un contador muestra cuántas lleva. Puedes salir de la página: el trabajo continúa mientras el servidor esté en marcha. Solo se genera un resumen a la vez.

## Qué contiene cada entrada

- El **título de la tarea** y una explicación breve (de qué va y qué se implementó).
- Un **enlace**: la incidencia de Jira si la tarea tiene una; si no, la merge/pull request si la tiene; si no, ningún enlace.

Un fallo parcial no hace perder nada: si un enlace no se puede resolver (por ejemplo, sin red o sin token del proveedor), la entrada se escribe sin él.

## Notas de una tarea

Haz clic en una tarea de cualquiera de las dos listas para abrir sus **notas** en una pestaña nueva, con el título de la tarea. La pestaña muestra el estado y la última actualización de la tarea, y después sus notas guardadas (los puntos clave descritos más abajo), una viñeta por línea. La pestaña solo lee: no se ejecuta ningún agente y no se cambia nada.

- Una tarea sin notas guardadas lo indica, explica que las notas solo se guardan cuando el interruptor del bloque de resumen está activado y el agente termina su último mensaje con ese bloque, y muestra como alternativa la petición original de la tarea (los primeros 1200 caracteres).
- Las filas son enlaces, así que también se pueden alcanzar con el teclado.

## Puntos clave

Cada *punto clave* es una viñeta de lo que implementó una tarea: el resumen los usa como explicación de la tarea. Salen de los propios mensajes del agente, así que no hace falta ninguna ejecución extra del agente:

- El primer prompt de una tarea, y cada mensaje que envías a su agente, termina con una breve instrucción que pide al agente cerrar su último mensaje con un bloque de 3 a 6 viñetas de una línea, escritas en el idioma de tu petición. Esos pocos tokens son todo el coste.
- Cuando la tarea **termina**, se lee del historial guardado de la tarea el mensaje más reciente del agente que tenga ese bloque, y sus viñetas se guardan como puntos clave. Se guardan con la tarea y se borran con ella.

El interruptor **Capturar un resumen del último mensaje del agente**, en la parte superior de la página de Resúmenes, lo activa y desactiva. Viene **desactivado por defecto**: hasta que lo actives, no se añade ninguna instrucción y no se guardan notas. Mientras esté desactivado, los prompts nuevos no reciben la instrucción y un cierre no guarda puntos clave.

- Mientras el interruptor esté activado y la tarea tenga puntos clave, el resumen los usa como explicación. Mientras esté desactivado, los puntos clave guardados se ignoran y cada resumen usa la petición original, incluso en tareas cuyas notas se guardaron antes.
- Si no los tiene, el resumen usa la petición original de la tarea. Eso pasa cuando la tarea terminó antes de esta función, el interruptor estaba desactivado, el agente ignoró la instrucción, la tarea se ejecutó en modo terminal o no tiene mensajes guardados. Generar un resumen nunca llama al agente.
- Terminar la tarea de nuevo reemplaza sus puntos clave. Si el mensaje más reciente del agente no tiene bloque, se descartan los anteriores para que el resumen nunca describa trabajo desactualizado.
- Las capturas se ejecutan en segundo plano, nunca retrasan el cierre de la tarea y se ejecutan como máximo dos a la vez; un fallo solo se escribe en el log.
- Los mensajes escritos directamente en la terminal de una tarea en modo terminal no reciben la instrucción.

## Ver y descargar

En **Resúmenes generados**, cada fichero ofrece:

- **Ver PDF**: muestra el PDF en la propia página.
- **Descargar PDF** y **Descargar Markdown**.

El Markdown es el formato de trabajo (fácil de leer, editar y pasar a un agente). El PDF se construye a partir de él cada vez que se ve o se descarga y no se guarda.

## Dónde están los ficheros

Los resúmenes son ficheros Markdown en `summaries/`, dentro de la [carpeta de datos](configuration.md#carpeta-de-datos), con el nombre `summary-<desde>_<hasta>.md`. Generar de nuevo el mismo periodo reemplaza el fichero. Mover la carpeta de datos también los mueve.

## Límites

- El PDF usa una fuente integrada: los caracteres fuera de los alfabetos de Europa occidental (por ejemplo, el chino) se muestran como `?`.
- Las tareas integradas se retiran del tablero pasada una semana, así que un periodo más antiguo ya no las lista.
- Una tarea cuya carpeta no existe en disco queda fuera de la previsualización, aunque no haga falta ningún agente para resumirla.
