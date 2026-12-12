# Tareas multiproyecto

> 🇬🇧 [English version](../multi-project.md) · [← README](../../README.es.md)

Una tarea, varios repositorios. Úsala cuando un único cambio afecta a más de un proyecto: una API y su cliente, una librería y la app que la usa, un backend y su repositorio de infraestructura.

## Cuándo usarla

| Quieres… | Usa |
|---|---|
| Cambiar un proyecto | Una tarea normal. Nada de esto aplica. |
| Que el agente **lea** otros proyectos como contexto (completado con `@`, leer código) | Una tarea normal con *Proyectos relacionados*, o un proyecto añadido como **Solo lectura**. |
| Que el agente **edite** varios proyectos a la vez | Una tarea multiproyecto: añade los demás proyectos en modo **Editar**. |

## Créala en tres pasos

1. En la pantalla de crear, elige el workspace. Será el **proyecto principal**.
2. Pulsa **Añadir proyectos**. Se abre un selector con filtro (funciona con muchos workspaces). Marca cada proyecto como **Solo lectura** o **Editar**.
3. Para cada proyecto en **Editar**, elige su propia **Rama base de <proyecto>**. Luego crea o inicia la tarea.

<p align="center">
  <img src="../screenshots/multi-project/multi-04-two-chosen.png" alt="Pantalla de crear con el proyecto principal y dos proyectos elegidos, cada uno con su modo y su rama base" width="1000" />
  <br />
  <sub>El proyecto principal y dos proyectos elegidos: el formulario solo lista lo que eliges.</sub>
</p>

## Qué ocurre al iniciar

```text
<carpeta contenedora de la tarea>/   <- el agente se ejecuta aquí (no es un repo git)
├── api/        worktree git de "api"      rama iwf/<tarea>   (proyecto principal)
├── client/     worktree git de "client"   rama iwf/<tarea>
└── infra/      worktree git de "infra"    rama iwf/<tarea>
```

- Se crea una **carpeta contenedora** con **un worktree git por proyecto editado**, cada uno en la misma rama de la tarea, creada desde la rama base de ese proyecto.
- El agente arranca en el contenedor y ve todos los proyectos juntos. Funciona en modo Chat y en modo Terminal.
- Los proyectos de solo lectura no se descargan: el agente puede leerlos, no cambiarlos.

## Revisar, finalizar e integrar

- **Diff**: una pestaña por repositorio. Abre el diff y cambia de pestaña para revisar cada proyecto por separado.
- **Finalizar**: hace commit en todos los repositorios de la tarea.
- **Integrar (merge)**: cada repositorio se integra en **su propia rama base**, uno tras otro.
  - Si un repositorio da conflicto, los demás no se tocan y la tarea queda en *conflicto*. Resuélvelo y vuelve a integrar: los repositorios ya integrados se omiten.
  - Solo cuando todos están integrados se eliminan los worktrees.
- **Descartar / Restablecer** actúan sobre todo el contenedor.

## Git, merge requests y Jira

- **Git**: cada proyecto conserva su historial. La tarea crea el mismo nombre de rama en cada repositorio; no se comparte nada entre ellos.
- **GitLab / GitHub**: si ya hay una merge request abierta en el proveedor para un repositorio, se integra primero allí y se omite el merge local de ese repositorio. Ver [Integraciones](integrations.md#integración-con-gitlab-y-github).
- **Jira**: la incidencia se vincula a la **tarea**, no a cada repositorio. Al convertir una incidencia en tarea se ofrecen *Proyectos relacionados* (solo lectura); para editar varios proyectos, crea la tarea desde la pantalla de crear. Ver [Integración con Jira](integrations.md#integración-con-jira-server--data-center).

## Conviene saber

- Los proyectos que se editan **no se pueden cambiar** una vez creada la tarea. Crea otra si necesitas añadir uno.
- Los hooks se ejecutan en la carpeta contenedora; consulta [Hooks de tareas](workspace.md#hooks-de-tareas) para actuar sobre un proyecto concreto.
- Las tareas de un solo proyecto se comportan igual que antes.

<p align="center">
  <img src="../screenshots/multi-project/multi-07-diff-tabs.png" alt="Vista de diff de una tarea multiproyecto con una pestaña por repositorio" width="1000" />
  <br />
  <sub>El diff de una tarea multiproyecto: una pestaña por repositorio.</sub>
</p>

Relacionado: [Espacio de trabajo, tablero y ciclo de vida](workspace.md) · [Integraciones](integrations.md) · [Primeros pasos](getting-started.md)
