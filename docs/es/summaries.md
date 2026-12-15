# Resúmenes de trabajo

> 🇬🇧 [English version](../summaries.md) · [← README](../../README.es.md)

La entrada **Resúmenes** de la barra lateral convierte las tareas de un periodo en un informe breve: de qué va cada tarea y, a grandes rasgos, qué se implementó, con un enlace a su incidencia de Jira o a su merge request. El informe se escribe en Markdown y se puede ver y descargar en PDF desde la misma página.

## Contenido

- [Generar un resumen](#generar-un-resumen)
- [Qué contiene cada entrada](#qué-contiene-cada-entrada)
- [Puntos clave](#puntos-clave)
- [Ver y descargar](#ver-y-descargar)
- [Dónde están los ficheros](#dónde-están-los-ficheros)
- [Límites](#límites)

## Generar un resumen

1. Abre **Resúmenes** en la barra lateral.
2. Elige dos fechas. Ambos días están incluidos. Una tarea pertenece al periodo si su **última actualización** cae dentro.
3. La página previsualiza lo que cubriría el informe, en dos secciones:
   - **Tareas hechas**: tareas integradas en su rama base.
   - **Tareas a medias**: tareas iniciadas sin estado final: en ejecución, esperando atención o revisión, en conflicto, fallidas, interrumpidas o detenidas por un límite de uso.

   El backlog (tareas nunca iniciadas) y las tareas descartadas no se incluyen.
4. Pulsa **Generar resumen**. El agente redacta una explicación concisa por tarea, una tras otra, y un contador muestra cuántas lleva. Puedes salir de la página: el trabajo continúa mientras el servidor esté en marcha. Solo se genera un resumen a la vez.

## Qué contiene cada entrada

- El **título de la tarea** y una explicación breve (de qué va y qué se implementó).
- Un **enlace**: la incidencia de Jira si la tarea tiene una; si no, la merge/pull request si la tiene; si no, ningún enlace.

Un fallo parcial no hace perder nada: si el agente no puede explicar una tarea, la entrada usa la petición original, y si un enlace no se puede resolver (por ejemplo, sin red o sin token del proveedor), la entrada se escribe sin él.

## Puntos clave

Cuando una tarea **termina**, una breve ejecución del agente en la carpeta de la tarea guarda sus *puntos clave*: de 3 a 6 viñetas de lo implementado. Se guardan con la tarea y se borran con ella.

- Si la tarea tiene puntos clave, el resumen los usa como explicación y **no** llama al agente para ella, de modo que el informe es rápido y no cuesta nada extra.
- Si no los tiene (la tarea terminó antes de esta función, fue descartada o la captura falló), el agente la explica al generar el resumen a partir de su petición y sus commits.
- Terminar la tarea de nuevo reemplaza sus puntos clave. Si la nueva captura falla, se descartan los anteriores para que el resumen nunca describa trabajo desactualizado.
- Las capturas se ejecutan en segundo plano, nunca retrasan el cierre de la tarea y se ejecutan como máximo dos a la vez; un fallo solo se escribe en el log.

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
- El agente usa tu modelo y runtime por defecto; una tarea sin carpeta en disco no se puede explicar y recurre a su petición.
