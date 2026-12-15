# Resúmenes de trabajo

> 🇬🇧 [English version](../summaries.md) · [← README](../../README.es.md)

La entrada **Resúmenes** de la barra lateral convierte las tareas de un periodo en un informe breve: de qué va cada tarea y, a grandes rasgos, qué se implementó.

## Cómo se usa

1. Abre **Resúmenes** y elige dos fechas. Ambos días están incluidos.
2. La página lista lo que cubriría el informe, en dos secciones:
   - **Tareas hechas**: tareas integradas en su rama base.
   - **Tareas a medias**: tareas iniciadas sin estado final (en ejecución, esperando atención o revisión, en conflicto, fallidas, interrumpidas o con límite de uso). El backlog y las tareas descartadas no se incluyen.
3. Pulsa **Generar resumen**. El agente redacta una explicación concisa por tarea, una tras otra; un contador muestra cuántas lleva. Puedes salir de la página: el trabajo continúa mientras el servidor esté en marcha.
4. El resultado aparece en **Resúmenes generados**, donde puedes **Ver PDF** (se muestra en la propia página), **Descargar PDF** o **Descargar Markdown**.

Una tarea pertenece a un periodo si su última actualización cae dentro de él.

## Qué contiene cada entrada

- El título de la tarea y su explicación (a partir de la petición original y de los commits de la tarea).
- Un enlace: la **incidencia de Jira** si la tarea tiene una; si no, la **merge/pull request** si la tiene; si no, ningún enlace.
- La explicación usa los puntos clave guardados al terminar la tarea: una breve ejecución del agente en la carpeta de la tarea que lista de 3 a 6 viñetas. Una tarea sin puntos clave (por ejemplo, terminada antes de esta función) la explica el agente a partir de su petición, como antes.
- Si el agente no puede explicar una tarea, la entrada usa la petición original, de modo que un fallo no hace perder el informe. Si un enlace no se puede resolver (por ejemplo, sin red), la entrada se escribe sin él.

## Ficheros

Los resúmenes se guardan como Markdown en `summaries/`, dentro de la [carpeta de datos](configuration.md), con el nombre `summary-<desde>_<hasta>.md`; generar de nuevo el mismo periodo reemplaza el fichero. El Markdown es el formato de trabajo (fácil de leer y editar para un agente). El PDF se construye a partir de él cada vez que se ve o se descarga y no se guarda.

El PDF usa una fuente integrada: los caracteres fuera de los alfabetos de Europa occidental se muestran como `?`.
