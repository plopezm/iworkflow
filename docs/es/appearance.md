# Apariencia

> 🇬🇧 [English version](../appearance.md) · [← README](../../README.es.md)

**Ajustes → Apariencia** cambia el aspecto de toda la app: esquema de color, tema de color, cuánta transparencia tienen los paneles y la ventana, y el estilo de los mensajes del chat. Las elecciones se guardan **en el servidor** (SQLite), no en el navegador, así que cualquier dispositivo desde el que abras iworkflow muestra el mismo aspecto y la página se dibuja con él desde el primer byte (sin parpadeo del tema por defecto).

<p align="center">
  <img src="../media/appearance.gif" alt="Ajustes, pestaña Apariencia: elegir un tema de color, mover el control de transparencia de paneles y alternar entre claro y oscuro" width="1000" />
</p>

## Qué puedes cambiar

| Tarjeta | Opción | Valores |
|---|---|---|
| Tema | Esquema de color | Claro, Oscuro o Auto (sigue al sistema operativo) |
| Tema de color | Paleta | Predeterminado, Océano, Bosque, Atardecer, Rosa (sustituyen el acento y las superficies) |
| Transparencia y estilo | Transparencia de paneles | 0-80 % (por defecto 28 %): cuánto fondo se ve a través de tarjetas, pestañas y barra lateral |
| | Desenfoque | 0-30 px (por defecto 14 px): desenfoque de cristal esmerilado detrás de los paneles translúcidos |
| | Transparencia de la ventana | 0-90 % (por defecto 42 %): cuánto deja ver el escritorio la ventana de la app (ver abajo) |
| | Mensajes del chat | Burbujas redondeadas (por defecto) o Clásico |
| | Tamaño del texto del agente | Pequeño, Normal (por defecto), Grande o Muy grande. Escala solo las respuestas del agente en el chat, para cuando cuesta leerlas |
| | Resplandor de acento | Activado (por defecto) o Desactivado: la luz suave del color de acento tras la interfaz |

*Restablecer valores* devuelve la tarjeta de transparencia a su estado inicial con un clic. Cada cambio se aplica al instante y se guarda en segundo plano; si el guardado falla, la tarjeta lo indica y mantiene el aspecto anterior.

<p align="center">
  <img src="../screenshots/appearance/settings-appearance.png" alt="Ajustes, pestaña Apariencia, con las tarjetas de esquema de color, tema de color y Transparencia y estilo" width="1000" />
</p>

## Transparencia en el navegador y en la app de escritorio

- **Transparencia de paneles y desenfoque** funcionan en todas partes: los paneles se vuelven cristal sobre el fondo de la página (el resplandor de acento y la paleta), en el navegador y en la app de escritorio.
- **Transparencia de la ventana** solo tiene efecto visible en la [app de escritorio](desktop.md#ventana-translúcida), donde la propia ventana puede dejar ver el escritorio. En una pestaña de navegador el fondo de la página no puede ser transparente, así que el control no cambia nada.

## Notas

- El aspecto es global a la instalación: no hay aspectos por usuario ni por workspace.
- `Auto` se resuelve en el navegador, por lo que sigue al sistema operativo sin viaje al servidor.
- El contraste se mantiene en claro y oscuro: el color del texto no depende de la transparencia.
