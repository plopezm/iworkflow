# Resúmenes de trabajo

> 🇬🇧 [English version](../summaries.md) · [← README](../../README.es.md)

La entrada **Resúmenes** de la barra lateral convierte las tareas de un periodo en un informe breve: una frase con lo que se pedía en cada tarea, otra con cómo se resolvió y un enlace a su incidencia de Jira o a su merge request. El informe se escribe en Markdown y se puede ver y descargar en PDF desde la misma página.

## Contenido

- [Generar un resumen](#generar-un-resumen)
- [Qué contiene cada entrada](#qué-contiene-cada-entrada)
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
4. Pulsa **Generar resumen**. Usar un agente es **opcional y está desactivado por defecto**, porque consume tokens: el interruptor **Describir cada tarea con un agente**, arriba en la página, lo activa. Con el interruptor **desactivado**, cada tarea muestra solo su petición original y no se ejecuta ningún agente. Con él **activado**, un agente lee cada tarea (su petición original y los mensajes que escribió su propio agente) y redacta las dos frases de su entrada. Se ejecuta una vez por tarea, unas pocas a la vez, con los ajustes de agente por defecto, así que una lista larga puede tardar varios minutos. Un contador muestra cuántas van. Puedes salir de la página: el trabajo sigue mientras el servidor esté activo. Solo se genera un resumen a la vez.

## Qué contiene cada entrada

Las tareas se agrupan por **workspace** (ordenados por nombre; las que no tienen workspace van al final), con las terminadas primero. En el PDF cada workspace es un encabezado y la **fecha de finalización** de una tarea terminada aparece en una columna a su izquierda (*In progress* si no ha terminado). La fecha de finalización es la última actualización de la tarea. Cada tarea tiene:

- El **título de la tarea**.
- **Request**: lo que se quería. Con el agente activado es una frase; desactivado, es la primera línea de la petición original.
- **Solution**: una frase con lo que se hizo, escrita en el idioma de la petición. Solo con el agente activado.
- Un **enlace**: la incidencia de Jira si la tarea tiene una; si no, la merge/pull request si la tiene; si no, ningún enlace.

Un fallo parcial no hace perder nada: si un enlace no se puede resolver (por ejemplo, sin red o sin token del proveedor), la entrada se escribe sin él. Si el agente no puede ejecutarse, o su respuesta no tiene las dos frases, la entrada muestra el comienzo de la petición original y la línea *Solution not available*.

No se añade nada a los prompts que envías a los agentes de tus tareas: el resumen se escribe después, solo con lo que la tarea ya tiene.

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
- Una tarea cuya carpeta no existe en disco queda fuera de la previsualización, porque su agente de resumen no tiene carpeta donde ejecutarse.
- Al agente solo se le da la parte más reciente de los mensajes de una tarea (unos 8.000 caracteres).
