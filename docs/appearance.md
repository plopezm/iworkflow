# Appearance

> 🇪🇸 [Versión en castellano](es/appearance.md) · [← README](../README.md)

**Settings → Appearance** changes the look of the whole app: color scheme, color theme, how transparent the panels and the window are, and the style of the chat messages. The choices are saved **on the server** (SQLite), not in the browser, so every device you open iworkflow from shows the same look and the page is drawn with it from the first byte (no flash of the default theme).

<p align="center">
  <img src="media/appearance.gif" alt="Settings, Appearance tab: choosing a color theme, moving the panel transparency slider and switching between light and dark" width="1000" />
</p>

## What you can change

| Card | Option | Values |
|---|---|---|
| Theme | Color scheme | Light, Dark or Auto (follows the operating system) |
| Color theme | Palette | Default, Ocean, Forest, Sunset, Rose (they override the accent and the surfaces) |
| Transparency and style | Panel transparency | 0-80 % (default 28 %): how much of the background shows through cards, tabs and the sidebar |
| | Blur | 0-30 px (default 14 px): frosted-glass blur behind the translucent panels |
| | Window transparency | 0-90 % (default 42 %): how much the desktop shows through the app window (see below) |
| | Chat messages | Rounded bubbles (default) or Classic |
| | Agent text size | Small, Normal (default), Large or Extra large. Scales only the agent's replies in the chat, for when they are hard to read |
| | Accent glow | On (default) or Off: the soft accent-colored light behind the interface |

*Restore defaults* resets the transparency card in one click. A change is applied immediately and saved in the background; if saving fails, the card says so and keeps the previous look.

<p align="center">
  <img src="screenshots/appearance/settings-appearance.png" alt="Settings, Appearance tab, with the color scheme, color theme and the Transparency and style cards" width="1000" />
</p>

## Transparency in the browser and in the desktop app

- **Panel transparency and blur** work everywhere: panels become glass over the page background (the accent glow and the palette), in the browser and in the desktop app.
- **Window transparency** only has a visible effect in the [desktop app](desktop.md#translucent-window), where the app window itself can let the desktop show through. In a normal browser tab the page background cannot be see-through, so the slider changes nothing there.

## Notes

- The look is global to the installation: there are no per-user or per-workspace looks.
- `Auto` resolves in the browser, so it follows the operating system without a round trip.
- Contrast is kept in light and dark: the text color does not depend on the transparency.
