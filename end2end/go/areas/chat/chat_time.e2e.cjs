// end2end/go/areas/chat/chat_time.e2e.cjs
// The date note of a chat message sits inside its bubble, bottom right and without tilt, also in a short bubble.
// The fake agent echoes the prompt ("eco: <prompt>"), and reports it as a user message when it says [usuario].
// Screenshots: set E2E_SHOTS_DIR.
const fs = require('fs');
const path = require('path');
const { taskDetail } = require('../task_actions/tasks_actions.e2e.cjs').helpers;

const tag = Date.now().toString();
const SHOTS = process.env.E2E_SHOTS_DIR || '/tmp/iwf-chat-time-shots';
const SHORT = 'ok [usuario]';

// Geometry of every bubble of the chat and of the note it holds.
const measure = (page) => page.locator('.transcript .msg').evaluateAll((bubbles) => bubbles.map((bubble) => {
  const note = bubble.querySelector('time.posit');
  const box = (el) => {
    const r = el.getBoundingClientRect();
    return { left: r.left, right: r.right, top: r.top, bottom: r.bottom };
  };
  return {
    user: bubble.classList.contains('msg-user'),
    text: bubble.textContent,
    bubble: box(bubble),
    note: note && box(note),
    transform: note && getComputedStyle(note).transform,
  };
}));

async function assertNotesInside(ctx, view) {
  const bubbles = await measure(ctx.page);
  ctx.assert(bubbles.some((b) => b.user) && bubbles.some((b) => !b.user), `${view}: faltan bocadillos de usuario o de agente`);
  for (const b of bubbles) {
    const which = `${view}, ${JSON.stringify(b.text.trim().slice(0, 40))}`;
    ctx.assert(b.note, `${which}: el bocadillo no tiene la hora`);
    ctx.assert(b.transform === 'none', `${which}: la hora está girada (${b.transform})`);
    const inside = b.note.left >= b.bubble.left && b.note.right <= b.bubble.right
      && b.note.top >= b.bubble.top && b.note.bottom <= b.bubble.bottom;
    ctx.assert(inside, `${which}: la hora se sale del bocadillo ${JSON.stringify([b.note, b.bubble])}`);
    ctx.assert(b.bubble.right - b.note.right < 24, `${which}: la hora no está a la derecha del bocadillo`);
    ctx.assert(b.bubble.bottom - b.note.bottom < 24, `${which}: la hora no está abajo del bocadillo`);
  }
  const loose = await ctx.page.locator('.transcript .tr-item > time').count();
  ctx.assert(loose === 0, `${view}: hay ${loose} horas fuera de su bocadillo`);
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  await ctx.screenshot(path.join(SHOTS, `${name}.png`));
}

module.exports = {
  name: 'chat_time',
  tests: [
    {
      name: 'chat time: la hora de cada mensaje queda dentro de su bocadillo, en escritorio y móvil',
      fn: async (ctx) => {
        await taskDetail(ctx, 'chattime', `hora-${tag}`, { start: true });
        await ctx.page.getByText(`eco: hora-${tag}`).first().waitFor({ timeout: 30000 });
        // A short message makes a narrow bubble, where a note placed by the row would drift away.
        await ctx.page.getByPlaceholder(/Escribe un mensaje/).fill(SHORT);
        await ctx.page.getByRole('button', { name: 'Enviar' }).click();
        await ctx.page.getByText(`eco: ${SHORT}`).first().waitFor({ timeout: 20000 });
        await assertNotesInside(ctx, 'escritorio');
        await shot(ctx, '1-desktop');
        await ctx.page.setViewportSize({ width: 390, height: 844 });
        await ctx.page.waitForTimeout(500);
        await assertNotesInside(ctx, 'móvil');
        await shot(ctx, '2-mobile');
      },
    },
  ],
};
