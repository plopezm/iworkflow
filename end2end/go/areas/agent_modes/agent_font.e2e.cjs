// end2end/go/areas/agent_modes/agent_font.e2e.cjs
// Go-mode e2e of Settings → Appearance → "Tamaño del texto del agente": each size is picked in the card, saved on the
// server, and scales only the agent's replies in the task chat. The fake agent echoes the prompt ("eco: <prompt>").
// Screenshots go to $SMOKE_SCREENSHOT_DIR (agent_font_settings.png, agent_font_<size>.png).
const path = require('path');
const { taskDetail } = require('../task_actions/tasks_actions.e2e.cjs').helpers;

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const tag = Date.now().toString();
const PROMPT = `fuente-${tag}: respuesta del agente para comprobar el tamaño del texto`;
// The sizes of the stylesheet (rem at 16 px): "normal" keeps Tailwind's text-sm (14 px).
const PIXELS = { small: 13, normal: 14, large: 16, xlarge: 18 };

const shot = async (ctx, name) => {
  const dir = process.env.SMOKE_SCREENSHOT_DIR;
  if (dir) await ctx.screenshot(path.join(dir, `agent_font_${name}.png`));
};

const choice = (ctx, size) => ctx.page.locator(`[data-appearance-choice="agentFont:${size}"]`).first();

async function pick(ctx, size) {
  await ctx.page.goto(`${ctx.base}/settings/appearance`, { waitUntil: 'domcontentloaded' });
  await ctx.page.locator('[data-appearance-card]').first().waitFor({ timeout: 15000 });
  const saved = ctx.page.waitForResponse((r) => new URL(r.url()).pathname === '/preferences/appearance' && r.request().method() === 'POST');
  await choice(ctx, size).click();
  ctx.assert((await saved).ok(), `no se guardó el tamaño ${size}`);
  await sleep(300);
}

const replySize = (ctx) => ctx.page.locator('.msg-assistant .markdown').first().evaluate((el) => parseFloat(getComputedStyle(el).fontSize));

module.exports = {
  name: 'agent_font',
  tests: [
    {
      name: 'tamaño del texto del agente: se elige en Apariencia, se guarda y escala solo las respuestas del chat',
      fn: async (ctx) => {
        await pick(ctx, 'normal');
        const task = await taskDetail(ctx, 'agentfont', PROMPT, { start: true, match: `fuente-${tag}` });
        const reply = ctx.page.locator('.msg-assistant .markdown').first();
        await reply.waitFor({ timeout: 30000 });
        const taskUrl = ctx.page.url();
        ctx.assert(task.id, 'la tarea no se creó');
        await shot(ctx, 'normal');
        ctx.assert((await replySize(ctx)) === PIXELS.normal, `normal debe medir ${PIXELS.normal}px`);
        const roleBefore = await ctx.page.locator('.msg-assistant .msg-role').first().evaluate((el) => getComputedStyle(el).fontSize);

        for (const size of ['small', 'large', 'xlarge']) {
          await pick(ctx, size);
          if (size === 'small') await shot(ctx, 'settings');
          await ctx.page.goto(taskUrl, { waitUntil: 'domcontentloaded' });
          await reply.waitFor({ timeout: 30000 });
          const attr = await ctx.page.evaluate(() => document.documentElement.getAttribute('data-agent-font'));
          ctx.assert(attr === size, `el documento debe llevar data-agent-font="${size}" (${attr})`);
          ctx.assert((await replySize(ctx)) === PIXELS[size], `${size} debe medir ${PIXELS[size]}px`);
          const role = await ctx.page.locator('.msg-assistant .msg-role').first().evaluate((el) => getComputedStyle(el).fontSize);
          ctx.assert(role === roleBefore, 'la etiqueta del rol no debe cambiar de tamaño');
          await shot(ctx, size);
        }

        // The choice is saved on the server: a reload keeps it, and the card marks it.
        await ctx.page.reload({ waitUntil: 'domcontentloaded' });
        await reply.waitFor({ timeout: 30000 });
        ctx.assert((await replySize(ctx)) === PIXELS.xlarge, 'el tamaño guardado debe sobrevivir a una recarga');
        await pick(ctx, 'normal');
      },
    },
  ],
};
