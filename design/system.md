# Design system: iworkflow

Source of truth: `web/tailwind.css` (Tailwind v4 `@theme` and `:root`). `web/static/app.css` is the built output of the same file (2 lines, minified); no values were taken from it. Only values found in the sources below are recorded. Re-synced 2026-12-18: the extra colors, the dark theme and the palettes are now recorded below. Re-synced 2026-12-26: no token changes; new component rules `.posit` and tab rows (see Component rules). Re-synced 2026-12-31: no token changes; added the dock tab and divider rules.

## Colors

| Token | Value | Usage | Source |
| --- | --- | --- | --- |
| `--c-bg` | `#ffffff` | Page and panel background | `web/tailwind.css` :root, line 54 |
| `--c-surface` | `#f6f6fa` | Cards, buttons (secondary), strips | `web/tailwind.css` :root, line 55 |
| `--c-surface-2` | `#ececf3` | Hover fill, progress track | `web/tailwind.css` :root, line 56 |
| `--c-surface-3` | `#e0e0ea` | Count pill, stronger hover | `web/tailwind.css` :root, line 57 |
| `--c-border` | `#dcdce6` | Hairline borders, inputs | `web/tailwind.css` :root, line 58 |
| `--c-fg` | `#18181b` | Primary text | `web/tailwind.css` :root, line 59 |
| `--c-muted` | `#6b6b76` | Secondary text, icons | `web/tailwind.css` :root, line 60 |
| `--c-accent` | `#5b4bdb` | Primary button, focus ring, progress bar | `web/tailwind.css` :root, line 61 |
| `--c-on-accent` | `#ffffff` | Text on accent | `web/tailwind.css` :root, line 62 |
| `--c-ok` | `#1f8f55` | Success mark, ok badges | `web/tailwind.css` :root, line 63 |
| `--c-warn` | `#b7791f` | Warning badges (not used in these artboards) | `web/tailwind.css` :root, line 64 |
| `--c-error` | `#d1384f` | Error mark | `web/tailwind.css` :root, line 65 |

Tints: the system writes them as Tailwind alpha utilities (`border-ok/40`, `bg-ok/10`). Artboards use the equivalent `color-mix(in srgb, var(--c-ok) 40%, transparent)`.

Contrast notes (checked by hand, WCAG AA 4.5:1 for small text):

- `--c-ok` text on its own 10% tint (`.badge-ok`) is about 3.6:1. It fails for small text. Existing badges such as "Lista para mezclar" have this problem. Not changed here; flagged for the parent.
- `--c-ok` on `--c-bg` is about 4.1:1. Use it only for glyphs (3:1 applies), with the words in `--c-fg`.
- `--c-error` on `--c-surface` is about 4.4:1. Same rule: glyph colored, text in `--c-fg`.
- `--c-muted` on `--c-bg` and `--c-surface` is 4.9 to 5.3:1. Passes.
- `--c-muted` on `--c-surface-2` is about 4.46:1. Do not put muted text there.
- `--c-on-accent` on `--c-accent` is about 6:1. Passes.

### Extra colors (light)

| Token | Value | Usage | Source |
| --- | --- | --- | --- |
| `--c-purple` | `#6d4fc2` | Secondary highlight | `web/tailwind.css` :root |
| `--c-pink` | `#be3f80` | Secondary highlight | `web/tailwind.css` :root |
| `--c-stage-backlog` | `#8b8b96` | Task stage: backlog | `web/tailwind.css` :root |
| `--c-stage-working` | `#b7791f` | Task stage: working | `web/tailwind.css` :root |
| `--c-stage-attention` | `#d1384f` | Task stage: needs attention | `web/tailwind.css` :root |
| `--c-stage-review` | `#2b78c8` | Task stage: review | `web/tailwind.css` :root |
| `--c-stage-done` | `#1f8f55` | Task stage: done | `web/tailwind.css` :root |

### Dark theme (`:root[data-theme="dark"]`, the primary look)

| Token | Value |
| --- | --- |
| `--c-bg` | `#0b0b12` |
| `--c-surface` | `#12121b` |
| `--c-surface-2` | `#1a1a26` |
| `--c-surface-3` | `#252534` |
| `--c-border` | `#2a2a3a` |
| `--c-fg` | `#e8e8ea` |
| `--c-muted` | `#8b8b94` |
| `--c-accent` | `#8b7dff` |
| `--c-on-accent` | `#0b0b12` |
| `--c-ok` | `#5fd38d` |
| `--c-warn` | `#f0b429` |
| `--c-error` | `#ff6b78` |
| `--c-stage-review` | `#6cb6ff` |

Source: `web/tailwind.css` `:root[data-theme="dark"]`. Four color palettes (`data-palette`: ocean, forest, sunset, rose) override the accent and tint the surfaces in both modes; artboards use the default palette.

## Typography

| Token | Value | Usage | Source |
| --- | --- | --- | --- |
| `--font-ui` | `ui-sans-serif, system-ui, -apple-system, "Segoe UI", Inter, Roboto, "Helvetica Neue", sans-serif` | All UI text | `web/tailwind.css` @theme, line 21 |
| `--font-mono` | `"JetBrains Mono", "SF Mono", ui-monospace, "SFMono-Regular", Menlo, Consolas, monospace` | Code, shortcuts | `web/tailwind.css` @theme, line 22 |
| `--font-display` | `var(--font-ui)` | Headings | `web/tailwind.css` @theme, line 23 |

Sizes used by the sources: 11px (`.eyebrow`, `.badge`), 12px (`.btn-*`, `text-xs`), 13px (`body`), 14px (`.muted`, `text-sm`), 20px (`.page-title` 1.25rem, `.task-title` text-xl). Weights: 500 (buttons), 600 (titles, badges), 700 (headings). Body line-height is the Tailwind default.

## Spacing

| Token | Value | Usage | Source |
| --- | --- | --- | --- |
| `.stack` gap | `0.75rem` (12px) | Vertical rhythm | `web/tailwind.css` `.stack`, line 261 |
| `.row` gap | `0.5rem` (8px) | Horizontal groups | `web/tailwind.css` `.row`, line 264 |
| `.card` padding | `0.75rem` (12px) | Cards, phone cards 12px | `web/tailwind.css` `.card` |
| Button padding | `0.375rem 0.75rem` | `.btn-*` | `web/tailwind.css` `.btn-primary`, line 274 |
| Touch minimum | `2.75rem` (44px) | Buttons, tabs, chips at `max-width: 640px` | `web/tailwind.css` mobile block |

## Radius

| Token | Value | Usage | Source |
| --- | --- | --- | --- |
| `--radius-sm` | `4px` | Small chips | `web/tailwind.css` @theme, line 26 |
| `--radius` | `6px` | Buttons, inputs | `web/tailwind.css` @theme, line 27 |
| `--radius-md` | `8px` | Menus | `web/tailwind.css` @theme, line 28 |
| `--radius-lg` | `12px` | Cards, panels | `web/tailwind.css` @theme, line 29 |
| `--radius-xl` | `16px` | Large surfaces | `web/tailwind.css` @theme, line 30 |

## Shadows

| Token | Value | Usage | Source |
| --- | --- | --- | --- |
| Graph node card | `0 1px 2px rgb(0 0 0 / 0.06)` | Task graph nodes, hover `0 1px 3px rgb(0 0 0 / 0.1)` | `web/tailwind.css` `.graph-node > article.card` |

No other shadows are used in these artboards. Menus use Tailwind's `shadow-lg`.

## Motion

| Token | Value | Usage | Source |
| --- | --- | --- | --- |
| Color transition | `150ms` | `.btn-*`, `.tab`, `.card` | `web/tailwind.css` `.btn-primary`, line 274 |
| Fast transition | `100ms` | `.sidebar-nav`, `.action-row` | `web/tailwind.css` `.sidebar-nav`, `.action-row` |
| Fade/slide | `0.3s ease-out` | `--animate-*` | `web/tailwind.css` @theme, lines 39 to 41 |
| Entrance easing | `cubic-bezier(0.2, 0.7, 0.2, 1)` over `0.45s` | `.reveal` | `web/tailwind.css` `.reveal` |
| Spinner | `0.7s linear infinite` | `.spinner`, `.is-busy` | `web/tailwind.css` "Busy state" |
| Progress | `1.4s ease-in-out infinite` | `.progress-bar` | `web/tailwind.css` "progress-slide" |

Reduced motion: `web/tailwind.css` global `@media (prefers-reduced-motion: reduce)` (line 308) sets animation to `0.001ms`, one iteration, and transitions to `0.001ms`. The spinner keeps a 2s cycle. Artboards in this folder go further: spinner and progress bar do not animate under `reduce`.

## Component rules

- `.btn-primary`: accent fill, on-accent text, 32px min height (44px on touch). One per panel, the main action.
- `.btn-secondary`: surface fill, fg text, border. Hover `--c-surface-2`.
- `.btn-*` disabled: `opacity: .5`, `cursor: not-allowed`.
- `.input`: bg fill, border, focus ring `0 0 0 3px` accent at 22%.
- `.badge`: pill, 11px semibold, dot marker. Variants: `badge-ok`, `badge-warn`, `badge-error`, `badge-info`, `badge-muted`.
- Focus: `2px` solid accent, offset `2px`.
- `.posit`: 9px message date note, `#fde68a` background, `#422006` text, rotated -2deg (`web/tailwind.css`).
- `.dock-tabbar`: 36px (44px on touch), surface fill, bottom border. `.dock-tab`: 12px, active on `--c-bg` with a 2px accent underline in the focused group (`web/tailwind.css`).
- `.dock-divider-row`: 1px border line, `col-resize`, 3px hit area each side, accent on hover (`web/tailwind.css`).
- `.bots-shell`: solid page and message bubbles, no glass (`web/tailwind.css`).
- `.board-tabs`: sub-tabs at every width, one pane visible at a time (`web/tailwind.css`).
- Icon buttons: `.icon-btn`, 28px, muted glyph, 36px on coarse pointers in the app.

Proposed in `design/push-changes/` only (not project tokens): the sync strip, the count pill (`count`), the status line, and the tooltip. They reuse the tokens above and are not yet in `web/tailwind.css`.
