// end2end/go/areas/chat/chat_flicker.e2e.cjs
// The chat transcript must not flicker: a bubble that is already on screen never animates again, and never dims
// after its entrance, when a new message arrives, the agent changes state or the user switches tab.
// A probe installed before the page loads records every `bubble-in` start per element and samples the opacity of the
// bubbles whose entrance has ended. With the fake agent (run_go.sh) the prompts are echoed; with a real pi agent
// (chat_flicker_real.sh sets IWF_E2E_REAL_AGENT=1) the prompts ask for one word, so the scenarios stay cheap.
const { taskDetail } = require('../task_actions/tasks_actions.e2e.cjs').helpers;

const REAL = process.env.IWF_E2E_REAL_AGENT === '1';
const TIMEOUT = REAL ? 120000 : 30000;
const tag = Date.now().toString();
let runs = 0;

const prompt = (word) => (REAL ? `Responde solo con la palabra ${word}, sin nada más.` : `${word}-${tag}`);

function installProbe() {
  const starts = new WeakMap();
  const finished = new WeakSet();
  const probe = { restarts: [], dims: [], starts: 0 };
  window.__flicker = probe;
  const label = (el) => `${el.className} | ${(el.textContent || '').trim().slice(0, 40)}`;
  document.addEventListener('animationstart', (event) => {
    if (event.animationName !== 'bubble-in') return;
    probe.starts += 1;
    const count = (starts.get(event.target) || 0) + 1;
    starts.set(event.target, count);
    if (count > 1) probe.restarts.push(label(event.target));
  }, true);
  document.addEventListener('animationend', (event) => {
    if (event.animationName === 'bubble-in') finished.add(event.target);
  }, true);
  const sample = () => {
    for (const msg of document.querySelectorAll('.msg')) {
      if (finished.has(msg) && Number(getComputedStyle(msg).opacity) < 0.99) probe.dims.push(`${label(msg)} | opacity=${getComputedStyle(msg).opacity} anims=${msg.getAnimations().map((a) => a.animationName || a.transitionProperty).join(',')}`);
    }
    requestAnimationFrame(sample);
  };
  requestAnimationFrame(sample);
}

const reset = (ctx) => ctx.page.evaluate(() => { window.__flicker.restarts = []; window.__flicker.dims = []; window.__flicker.starts = 0; });
const read = (ctx) => ctx.page.evaluate(() => window.__flicker);
const box = (ctx) => ctx.page.locator('[data-composer-input]');
const assistants = (ctx) => ctx.page.locator('.msg-assistant');

// Opens a started task with the probe installed and waits for the first answer of the agent.
async function chat(ctx) {
  runs += 1;
  await ctx.page.addInitScript(installProbe);
  const t = await taskDetail(ctx, `flicker${runs}`, prompt('uno'), { start: true, match: REAL ? 'Responde solo' : `uno-${tag}` });
  await assistants(ctx).first().waitFor({ timeout: TIMEOUT });
  // A real agent that failed to start also leaves a bubble: the scenarios only mean something with a real answer. The
  // user's own prompt holds the word too, so only the text of the assistant bubbles counts, and there is no fallback
  // when it never comes.
  if (REAL) {
    await ctx.page.waitForFunction(
      () => [...document.querySelectorAll('.msg-assistant')].some((el) => /uno/i.test(el.textContent) && !/eco:/i.test(el.textContent)),
      null,
      { timeout: TIMEOUT },
    );
  }
  await settled(ctx);
  return t;
}

// Waits until the transcript stops changing (1.5 s without a change): a streaming agent has finished its answer, so a
// late bubble cannot be mistaken for a flicker, or hide one.
async function settled(ctx) {
  const deadline = Date.now() + TIMEOUT;
  let last = null;
  let stable = 0;
  while (Date.now() < deadline) {
    const text = await ctx.page.evaluate(() => document.querySelector('[data-follow-bottom]')?.textContent ?? '');
    stable = text === last ? stable + 1 : 0;
    if (stable >= 3) return;
    last = text;
    await ctx.page.waitForTimeout(500);
  }
  throw new Error('el transcript no se estabilizó');
}

// Sends a message and waits until the agent has added an answer and finished it.
async function send(ctx, word) {
  const before = await assistants(ctx).count();
  await box(ctx).fill(prompt(word));
  await box(ctx).press('Control+Enter');
  await ctx.page.waitForFunction(
    (n) => document.querySelectorAll('.msg-assistant').length > n,
    before,
    { timeout: TIMEOUT },
  );
  await settled(ctx);
}

function assertSteady(ctx, probe, what) {
  ctx.assert(probe.restarts.length === 0, `${what}: una burbuja repitió su animación: ${probe.restarts.join(' ; ')}`);
  ctx.assert(probe.dims.length === 0, `${what}: una burbuja ya mostrada bajó de opacidad: ${probe.dims.slice(0, 3).join(' ; ')}`);
}

module.exports = {
  name: 'chat_flicker',
  tests: [
    {
      name: 'chat: un mensaje nuevo no hace parpadear las burbujas ya mostradas',
      fn: async (ctx) => {
        await chat(ctx);
        await ctx.page.waitForTimeout(800); // lets the first entrance end
        await reset(ctx);
        await send(ctx, 'dos');
        await send(ctx, 'tres');
        await ctx.page.waitForTimeout(1500);
        const probe = await read(ctx);
        ctx.assert(probe.starts >= 2, `deberían animarse las burbujas nuevas (animaciones vistas: ${probe.starts})`);
        assertSteady(ctx, probe, 'tras mensajes nuevos');
      },
    },
    {
      name: 'chat: cambiar de pestaña y volver no anima ni atenúa los mensajes',
      fn: async (ctx) => {
        await chat(ctx);
        await send(ctx, 'dos');
        await ctx.page.waitForTimeout(1200); // entrances over
        await reset(ctx);
        const tabs = ctx.page.getByRole('tab');
        const names = (await tabs.allInnerTexts()).map((n) => n.trim());
        ctx.assert(names.length >= 2, `se esperaban al menos dos pestañas en el detalle (vistas: ${names.join(', ')})`);
        // The chat is the tab that is selected now; any other tab hides it.
        const selected = await tabs.evaluateAll((els) => els.findIndex((el) => el.getAttribute('aria-selected') === 'true'));
        ctx.assert(selected >= 0, `ninguna pestaña seleccionada (vistas: ${names.join(', ')})`);
        const other = selected === 0 ? 1 : 0;
        for (let i = 0; i < 3; i += 1) {
          await tabs.nth(other).click();
          await ctx.page.waitForTimeout(400);
          await tabs.nth(selected).click();
          await ctx.page.waitForTimeout(400);
        }
        await assistants(ctx).first().waitFor({ state: 'visible', timeout: 10000 });
        const probe = await read(ctx);
        ctx.assert(probe.starts === 0, `al cambiar de pestaña no debe empezar ninguna animación (vistas: ${probe.starts})`);
        assertSteady(ctx, probe, 'tras cambiar de pestaña');
      },
    },
  ],
};
