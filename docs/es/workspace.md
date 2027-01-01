# Espacio de trabajo, tablero y ciclo de vida de la tarea

> 🇬🇧 [English version](../workspace.md) · [← README](../../README.es.md)

La interfaz es un espacio de trabajo estilo IDE: cada pantalla (tablero, tarea, diff, terminal, ajustes, ficheros…) se abre como **pestaña** dentro de grupos que puedes dividir arrastrando. Las pestañas se reordenan arrastrándolas dentro de su barra, se mueven a otro grupo o se sueltan en una división nueva.

- **Explorador de ficheros y editor** (con resaltado de sintaxis) sobre un workspace o sobre el worktree de una tarea. En el panel de la tarea: **Revisión → Explorar ficheros**.
- **Buscar y abrir ficheros desde una tarea en ejecución:** pulsa **Shift** dos veces seguidas (o el botón **⌕ Buscar** de la cabecera de la tarea) para abrir la ventana de búsqueda. Busca en el worktree de la tarea y en sus proyectos relacionados, agrupados por proyecto, y los filtros son **Todo**, **Ficheros** (nombres y rutas, con coincidencia aproximada), **Contenido**, **Símbolos** (con codegraph cuando el proyecto lo tiene, si no con un índice ligero propio) y **Acciones** (*Ver cambios*, *Abrir con…*, *Terminal*). **Tab** / **Shift+Tab** cambian el filtro, las flechas recorren los resultados, **Enter** abre el elegido y **Esc** cierra la ventana; una vista previa muestra las líneas alrededor del acierto. Un fichero se abre en una pestaña de un panel junto al agente, y las pestañas y el ancho de ese panel se guardan por tarea. El panel de la tarea se pliega mientras hay ficheros abiertos. Guardar un fichero crea un commit en la rama de la tarea. Cuando el agente cambia un fichero abierto y no tienes cambios sin guardar, el editor se recarga solo; si los tienes, aparece un aviso y no se sobrescribe nada hasta que elijas. En pantallas estrechas el panel ocupa toda la pantalla y un botón **Volver** lleva de nuevo a la tarea.
- Los ficheros y carpetas modificados, añadidos, sin seguimiento, borrados o en conflicto se colorean según `git status`.
- Mientras editas, el margen izquierdo marca las líneas añadidas, modificadas y borradas respecto a `HEAD` (como en VS Code).
- Al **editar una tarea**, los límites de CPU y memoria están en *Opciones avanzadas*.
- **Proyectos relacionados:** la pantalla de editar tarea lista los demás workspaces en *Proyectos relacionados*, y la de crear ofrece la misma elección como *Solo lectura* en *Añadir proyectos* (ver abajo). La tarea conserva los que marques; al arrancar, su agente recibe sus rutas y la indicación de no modificarlas, puede leer sus ficheros y, si existen, consultar el codegraph de cada proyecto (`.codegraph/`) y su memoria engram (solo si `engram` está instalado). Claude además recibe las carpetas con `--add-dir`, y sus herramientas de edición (`Edit`, `Write`, `NotebookEdit`) tienen denegado escribir en ellas. Los comandos de shell no están aislados, así que no es una garantía absoluta. Al escribir `@` en el prompt se completan ficheros del proyecto actual y de los marcados, escritos como `@<proyecto>:<ruta>` (los espacios del nombre del proyecto pasan a guiones).
- **Tareas multiproyecto:** una tarea puede editar varios proyectos a la vez. En la pantalla de crear, el workspace que eliges es el *proyecto principal* y *Añadir proyectos* abre un selector con filtro (escala a muchos workspaces). En él, cada proyecto se añade en uno de dos modos: *Solo lectura* (proyecto relacionado: el agente lo lee) o *Editar* (el agente también lo modifica, en su propia carpeta y su propia rama). En el formulario solo se ven los proyectos elegidos, y cada proyecto en *Editar* tiene su propia *Rama base de <proyecto>*. Al arrancar la tarea se crea una carpeta contenedora con un worktree de git por proyecto editado, en la misma rama de tarea; el agente se ejecuta en el contenedor y la vista de diff muestra una pestaña por repositorio. Al finalizar se hace commit en cada repositorio y al integrar se fusiona cada uno en su propia rama base (un conflicto en uno detiene los demás y deja la tarea en conflicto, para resolverlo y reintentar; si hay una merge request abierta en el proveedor para un repositorio, se fusiona allí primero). Los proyectos editados no se pueden cambiar tras crear la tarea. Las tareas de un solo proyecto funcionan como antes. Guía completa: [Tareas multiproyecto](multi-project.md).

## Tablero por workspace

Cada workspace tiene su propio **tablero**: un lienzo de nodos de tarea unidos por flechas (`/board/<workspace>`; `/` abre el primer workspace por nombre). Al pulsar un workspace en la barra lateral se abre su tablero, y los chips de workspace de la parte superior del tablero permiten cambiar de uno a otro. El menú del elemento de la barra lateral conserva **Ver ficheros** (el árbol del proyecto), **Abrir terminal** y **Gestionar workspaces**, y añade **Fijar** / **Desfijar** (ver abajo).

## Barra lateral: grupos, fijados y filtro

La sección Workspaces de la barra lateral de inicio puede crecer mucho, así que se puede organizar:

- **Grupos:** el **+** junto a *Workspaces* crea un grupo: un diálogo pide su nombre (Aceptar / Cancelar; Escape cancela). Un grupo es un bloque plegable con su nombre, color y número de workspaces; un solo nivel, sin grupos anidados. Su cabecera **▾/▸** lo pliega o despliega, y el estado lo guarda el servidor, así que sobrevive a las recargas. Su menú **…** lo renombra, abre la pantalla de grupos (**Gestionar grupos**) o lo elimina. Al eliminar un grupo sus workspaces no se pierden: vuelven a la lista de sin grupo. Los workspaces sin grupo aparecen debajo de los grupos.
- **Pantallas de grupos:** los grupos tienen sus propias pantallas bajo **Workspaces**, con migas de pan (*Workspaces > Grupos > Familia*). El botón **Grupos** de la pantalla **Workspaces** abre la lista: una línea por grupo con su color, nombre y número de workspaces, y un formulario para **Crear grupo**. **Abrir** muestra un grupo: cambias su nombre y su color en el propio sitio (cada cambio se guarda al hacerlo), ves sus workspaces, fijados incluidos, cada uno con **Quitar del grupo**, y puedes **Eliminar grupo**, que conserva sus workspaces sin grupo. Un grupo nunca asigna workspaces: un workspace se mete en un grupo desde su propia pantalla **Editar**, con el selector **Grupo**, y cada fila de la lista de **Workspaces** muestra su grupo. Los colores y las asignaciones solo se editan ahí: los menús de la barra lateral ya no los ofrecen.
- **Atención:** un grupo plegado muestra un punto cuando alguno de sus workspaces tiene una tarea que te necesita.
- **Fijados:** **Fijar** en el menú **…** de un workspace lo lista en un bloque *Fijados* encima de los grupos. Un workspace fijado aparece solo ahí, no dentro de su grupo, pero sigue siendo miembro de su grupo en la pantalla de grupos.
- **Filtro:** un icono de lupa a la derecha del título Workspaces, junto al + que crea un grupo, abre el cuadro de búsqueda; está cerrado por defecto. El cuadro filtra la lista por nombre o rama. El icono lo cierra mientras está vacío (Escape también), y una búsqueda con texto se queda abierta hasta que se borre el texto. Los grupos sin coincidencias se ocultan, y los que coinciden se despliegan para mostrarlas, sin cambiar su estado guardado de plegado (su botón de plegar está deshabilitado mientras el filtro está activo). Cuando nada coincide, la barra lateral lo indica.

- **Grafo de dependencias:** arrastra desde el puerto derecho de un nodo hasta otra tarea para que esta espere a la primera. Selecciona una flecha para borrarla. Las autorreferencias, los duplicados, los ciclos, las flechas entre workspaces y las flechas hacia una tarea que ya no está en *Por hacer* se rechazan con un mensaje.
- **Disparador al integrar:** una tarea con predecesoras arranca sola, sobre su rama base configurada, cuando **todas** están `merged`. Una tarea en *Por hacer* sin predecesoras se inicia a mano con **Iniciar**. Las flechas se dibujan atenuadas mientras la predecesora está pendiente, con una línea discontinua en movimiento mientras trabaja y en verde continuo cuando está integrada. (Las condiciones de arista todavía no están implementadas; el modelo deja sitio para ellas.)
- **Tareas anidadas y en paralelo:** *Añadir tarea siguiente* crea una tarea que depende de la seleccionada; *Añadir tarea en paralelo* crea una con las mismas predecesoras. Ambas se crean en *Por hacer*.
- **Lienzo:** arrastra el fondo para desplazarte, usa la rueda para hacer zoom y **Ajustar vista** para encuadrar todo. Las posiciones de los nodos se guardan; las tareas sin posición guardada se colocan automáticamente por capas.
- **Panel de tareas sueltas:** a la izquierda se listan las tareas sin flechas ni posición guardada (todas las creadas con *Nueva tarea* empiezan aquí) con sus acciones habituales (Iniciar, Editar, Borrar, Abrir, Integrar…), de modo que pueden ejecutarse por separado sin ninguna cadena. Arrastra una tarjeta al lienzo, o pulsa **Añadir al grafo**, para convertirla en nodo; las tareas creadas con *Añadir siguiente / en paralelo* van directamente al grafo. **Quitar del grafo** en un nodo borra todas sus flechas y su posición guardada (de forma atómica) y la devuelve a este panel; las sucesoras que se quedan sin predecesoras pasan a ser tareas sueltas normales. El panel se pliega y muestra su contador; en pantallas de menos de 768 px pasa a ser un selector **Sueltas (N) / Grafo**.

## Ramas de un workspace

Cada tarjeta de la lista de **Workspaces** tiene el botón **Ramas**, entre **Abrir terminal** y **Quitar**. Abre la pantalla de ramas del workspace, que lista sus ramas locales y remotas (las remotas aparecen como `origin/...`) y permite borrarlas:

- **Buscar:** el cuadro de búsqueda filtra por nombre mientras escribes; el filtro se aplica en el servidor y se mantiene al borrar.
- **Borrar una rama:** cada fila tiene **Eliminar**. Una rama local se borra con `git branch -D`; una remota se borra del remoto con `git push <remoto> --delete`, así que deja de existir también para los demás. Ambas piden confirmación antes de hacer nada.
- **Borrar varias:** marca las casillas y pulsa **Eliminar seleccionadas**. Pide confirmación una vez para el lote. Cada rama tiene su propio resultado: una que falla no impide borrar las demás, y el resultado de cada una se muestra al terminar.
- **Ramas protegidas:** no se pueden borrar, y su fila dice por qué: la rama actual, la rama base del workspace, una rama desplegada en algún worktree, una rama de una tarea que sigue activa, y la rama por defecto del remoto (`origin/HEAD`). La comprobación se hace en el momento de borrar, con el estado actual de git.

## Ciclo de vida de una tarea

<p align="center">
  <img src="../media/task-review.gif" alt="Revisión de una tarea en iworkflow: lanzar un agente, seguirlo en vivo, revisar su diff e integrarlo" width="1000" />
  <br />
  <sub>Una tarea de principio a fin: lanzar, seguir al agente en vivo, revisar el diff e integrar.</sub>
</p>

```text
starting → running ⇄ idle → finishing → awaiting_review → merged
                                              │               ↘ discarded
                                              ↓
              conflict · failed · interrupted ── Reanudar (gentle-shell --continue)
              rate_limited ── se reanuda sola cuando se renueva el límite de uso
```

| Situación | Qué hace la app |
|---|---|
| Finalizar una tarea | Un diálogo lista los procesos que usan el worktree (una terminal, un servidor de desarrollo, un hijo que dejó el agente): su directorio de trabajo, ejecutable o archivos abiertos están dentro. El agente de la propia tarea no aparece; se detiene igualmente. A los procesos marcados se les pide salir (SIGTERM y, pasados unos segundos, se matan; Windows los termina al instante) antes del commit, los desmarcados siguen en marcha y *Cancelar* no cambia nada. En Windows solo se detectan el ejecutable y el directorio de trabajo, no los archivos abiertos. |
| Falla finalizar, descartar o integrar | La tarea vuelve al estado que tenía: `interrupted` si el agente ya se había detenido (se puede reanudar y finalizar), o el estado anterior en otro caso, mostrando el error. Un merge que ya se hizo no se puede deshacer, así que la tarea queda `merged` aunque se cancele la petición. |
| Conflicto al integrar | `merge --abort`; la tarea pasa a `conflict` y conserva el worktree. Reanuda el agente para resolverlo. |
| Rama base con cambios sin commitear | Rechaza el merge sin tocar nada. |
| Rama base sin checkout | Integra en un worktree temporal. |
| Reinicio del servidor | Las tareas activas pasan a `interrupted`; se pueden reanudar. |
| Límite de uso del proveedor alcanzado | La tarea pasa a `rate_limited` y se reanuda automáticamente cuando el límite se renueva (también puede reanudarse a mano). Consulta [Límites de uso](#límites-de-uso). |

## Límites de uso

<p align="center"><img src="../media/usage-limits.gif" alt="La barra de uso con las ventanas de cinco horas y semanal de Claude y Codex, con colores de aviso y de nivel crítico" width="1000" /></p>

La app muestra cuánto has consumido de tus límites de suscripción, para que sepas si un agente está a punto de verse limitado antes de lanzar más tareas.

- Una **barra de uso** muestra, por proveedor, la ventana móvil de cinco horas y la ventana semanal (siete días) con su porcentaje consumido y la hora de renovación. El color pasa a *aviso* desde el 70 % y a *crítico* desde el 90 %.
- **Claude** se lee de las credenciales OAuth que Claude Code guarda en tu máquina y del endpoint de uso de Anthropic; **Codex** (ChatGPT), de los límites de tasa que Codex escribe en sus ficheros de sesión, sin red. Cuando un proveedor falla, se muestra la última lectura correcta marcada como *desactualizada*; si no existe ninguna, indica que no está disponible.
- Cuando un agente alcanza el límite, la tarea pasa a `rate_limited` y iworkflow la reanuda sola cuando la ventana se renueva.
- Leer el uso de Claude es opcional y usa [`IWF_CLAUDE_CREDENTIALS`, `IWF_CLAUDE_USAGE_URL` e `IWF_CODEX_SESSIONS_DIR`](configuration.md#variables-de-entorno).

## Hooks de tareas

<p align="center"><img src="../media/task-hooks.gif" alt="Creación de un hook de script, asignación a un evento del proyecto y ejecución al arrancar una tarea" width="1000" /></p>

La pestaña **Hooks** (⚓) contiene una biblioteca de acciones que se ejecutan **antes o después de que una tarea arranque o termine**. Crea un hook una vez y asígnalo a los proyectos a los que se aplique.

- **Tipo:** un *script* (un programa o una línea de comandos completa, con argumentos, variables de entorno y directorio de trabajo opcionales) o un *agente* (un prompt que ejecuta una sesión de agente).
- **Eventos y momentos:** `task start` y `task finish`, cada uno *antes* (pre) o *después* (post). Cada asignación es un proyecto, un evento y un momento; los hooks de una misma asignación se ejecutan en el orden que fijas arrastrándolos.
- **En caso de fallo:** por asignación, *block* (aborta la acción), *warn* (informa y continúa) o *ignore*.
- **Plantillas:** los argumentos y los prompts de agente pueden usar campos de la ejecución, como `{{.Branch}}`, `{{.TaskTitle}}`, `{{.WorktreePath}}` o `{{.WorkspacePath}}`; un campo desconocido es un error, nunca un valor vacío.
- **Prueba e historial:** *Probar* ejecuta un hook una vez en el directorio del proyecto sin registrar nada; la pestaña de historial lista cada ejecución con su resultado. Cada hook tiene un tiempo máximo para que uno bloqueado no retenga una tarea para siempre.
- El detalle de la tarea muestra los hooks que se ejecutaron para esa tarea.
- **Tareas multiproyecto:** el hook se ejecuta en la carpeta contenedora de la tarea (`IWF_WORKTREE_PATH` y `{{.WorktreePath}}` apuntan a ella), que no es un repositorio git; cada proyecto es una subcarpeta con su propio worktree. `{{.WorkspacePath}}` sigue siendo el proyecto principal. Para actuar sobre un proyecto adicional, fija el directorio de ejecución del hook en esa subcarpeta (una ruta relativa parte del contenedor).
