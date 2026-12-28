# Modos del agente: Chat y Terminal

> 🇬🇧 [English version](../agent-modes.md) · [← README](../../README.es.md)

Una tarea ejecuta siempre el mismo tipo de agente (`gentle-shell`, `pi`, `claude`, `cursor` o `agy`). Lo que cambia entre modos es **cómo hablas con él** en la página de la tarea.

| | Chat | Terminal |
|---|---|---|
| Qué ves | Transcripción del agente (razonamiento, llamadas a herramientas, respuestas) y una caja de mensaje | La TUI del propio agente dentro de un terminal xterm, sin caja de mensaje |
| Cómo hablas con el agente | Caja de mensaje: prompt, *steer* y *follow-up*, adjuntos, dictado, `@` ficheros y `/` comandos | Escribes directamente en el terminal (con barra de teclas táctil en el móvil) |
| Diálogos del agente | Tarjetas con botones (Sí / No / Cancelar) | Los que dibuja la propia TUI |
| Estado de la tarea | Lo emite el protocolo del agente | Lo emite un canal lateral privado (en ejecución, esperando, necesita atención) |
| Sesión nueva | Disponible | No disponible: un lanzamiento nuevo necesita un primer prompt y no hay caja de mensaje |
| Pensado para | Móvil y seguimiento cómodo de lo que hace el agente | Usar la interfaz nativa del agente tal cual |

## Chat (por defecto)

<p align="center">
  <img src="../screenshots/agent-modes/task-chat-mode.png" alt="Tarea en modo Chat: transcripción del agente, un diálogo pendiente y la caja de mensaje" width="1000" />
  <br />
  <sub>Tarea en modo Chat: transcripción, diálogo del agente pendiente de respuesta y caja de mensaje abajo.</sub>
</p>

El servidor se comunica con el agente por su protocolo estructurado (RPC de pi/gentle-shell, stream de Claude, ACP en Cursor y agy) y pinta la conversación como HTML. Es el modo con más capacidades: mensajes mientras el agente trabaja, imágenes adjuntas, dictado por voz y respuesta a diálogos con un clic. Las capacidades exactas de cada runtime están en [Configuración → Runtimes de agente](configuration.md#runtimes-de-agente).

## Terminal

<p align="center">
  <img src="../screenshots/agent-modes/task-terminal-mode.png" alt="Tarea en modo Terminal: un terminal con la interfaz del agente y la barra de teclas inferior" width="1000" />
  <br />
  <sub>Tarea en modo Terminal. La captura sale de los e2e, que usan un agente falso: en un uso real el terminal muestra la TUI de pi, gentle-shell o Claude.</sub>
</p>

La página monta una sesión de terminal que ejecuta la TUI del agente en el worktree de la tarea. Funciona con pi, gentle-shell y Claude. Codex informa del mismo estado cuando apruebas sus hooks de iworkflow en su propia revisión (ver [configuración](configuration.md)); hasta entonces la tarea funciona sin eventos de estado. Aunque no haya protocolo estructurado, el estado de la tarea se mantiene al día por un canal lateral privado, así que el tablero y la lista *Requieren atención* siguen funcionando igual.

Qué se mantiene respecto al chat: los proyectos relacionados se entregan al agente, se aplican los límites de memoria y CPU, y las imágenes del primer prompt se pasan al agente como ficheros privados. Los detalles y límites conocidos están en [Configuración → Modo de agente por defecto](configuration.md#modo-de-agente-por-defecto).

## Elegir el modo

1. **Por defecto, para todas las tareas nuevas:** **Configuración → General → Terminal → Modo agente por defecto**. Se guarda al cambiar el selector. La primera vez que abres la aplicación se pregunta una sola vez.
2. **Por tarea:** el campo **Modo del agente** del formulario de la tarea ofrece *Por defecto (según ajustes)*, *Chat* y *Terminal*. Una tarea con *Por defecto* sigue el ajuste global; con *Chat* o *Terminal* conserva su modo aunque el ajuste cambie.

<p align="center">
  <img src="../screenshots/agent-modes/settings-default-agent-mode.png" alt="Configuración, pestaña Terminal, tarjeta Modo agente por defecto con Terminal seleccionado" width="1000" />
  <br />
  <sub>Configuración → General → Terminal → Modo agente por defecto.</sub>
</p>

> Una tarea sin iniciar no tiene sesión todavía, así que su página muestra la misma zona en ambos modos; el modo se aprecia al iniciarla.

## Regenerar las capturas

Salen de los e2e en modo Go (`end2end/go/agent_view_mode.e2e.cjs` y `end2end/go/default_agent_mode.e2e.cjs`), que usan agentes falsos y no gastan modelo:

```bash
SMOKE_DEVICE_SCALE=1.5 IWF_E2E_RUN_DIR=/tmp/shots end2end/go/run_go.sh agent_view_mode
```

Las imágenes quedan en `/tmp/shots/screenshots`. Copia a `docs/screenshots/agent-modes/` las que cambien: `02-task-in-chat-mode.png` → `task-chat-mode.png`, `06-terminal-task-idle-after-side-channel.png` → `task-terminal-mode.png` y `03-settings-terminal.png` → `settings-default-agent-mode.png`. Los requisitos del runner están en `end2end/go/README.md`.
