// end2end/go/default_agent_mode.e2e.cjs
// Go-mode e2e of the "Modo agente por defecto" card of Configuración > Recursos. The card is lazy-loaded by
// the tab and saves as soon as the select changes. Default (Chat), the change to Terminal, its persistence
// after a reload and an unknown value are checked. The setting is global and the DB is shared, so the test
// that stores Terminal puts Chat back in a finally block. The suite runs in Spanish.

const CARD = '#agent-mode-card';
const SELECT = '#default-agent-mode';

const select = (ctx) => ctx.page.locator(SELECT);

async function openResourcesTab(ctx) {
  await ctx.goto('/settings');
  await ctx.page.locator('#settings-page').getByRole('tab', { name: 'Recursos', exact: true }).click();
  await select(ctx).waitFor({ timeout: 10000 });
}

async function reloadAndReopenTab(ctx) {
  await ctx.page.reload({ waitUntil: 'domcontentloaded' });
  await ctx.page.locator('#settings-page').getByRole('tab', { name: 'Recursos', exact: true }).click();
  await select(ctx).waitFor({ timeout: 10000 });
}

// Chooses `value` and waits for the swapped card to show it as the stored one.
async function choose(ctx, value) {
  await select(ctx).selectOption(value);
  await ctx.page.waitForFunction(
    ([sel, v]) => document.querySelector(sel)?.value === v,
    [SELECT, value],
    { timeout: 10000 },
  );
}

module.exports = {
  name: 'default_agent_mode',
  tests: [
    {
      name: 'default: the card offers Chat and Terminal and starts on Chat',
      fn: async (ctx) => {
        await openResourcesTab(ctx);
        const options = await select(ctx).locator('option').allInnerTexts();
        ctx.assert(JSON.stringify(options) === JSON.stringify(['Chat', 'Terminal']), `options: ${options}`);
        ctx.assert((await select(ctx).inputValue()) === 'chat', 'the default must be chat');
        await ctx.page.locator(CARD).getByText('Modo agente por defecto').first().waitFor();
      },
    },
    {
      name: 'save: choosing Terminal persists after a reload, and Chat restores the default',
      fn: async (ctx) => {
        try {
          await openResourcesTab(ctx);
          await choose(ctx, 'terminal');
          await reloadAndReopenTab(ctx);
          ctx.assert((await select(ctx).inputValue()) === 'terminal', 'terminal must survive the reload');
        } finally {
          await openResourcesTab(ctx);
          await choose(ctx, 'chat');
        }
        await reloadAndReopenTab(ctx);
        ctx.assert((await select(ctx).inputValue()) === 'chat', 'chat must be back after the reset');
      },
    },
    {
      name: 'invalid: an unknown mode is refused and the stored one stays',
      fn: async (ctx) => {
        await openResourcesTab(ctx);
        const status = await ctx.page.evaluate(async () => {
          const response = await fetch('/preferences/agent-mode', {
            method: 'POST',
            headers: { 'Content-Type': 'application/x-www-form-urlencoded', 'HX-Request': 'true' },
            body: 'mode=tui',
          });
          return { code: response.status, body: await response.text() };
        });
        ctx.assert(status.code === 200, `status ${status.code}`);
        ctx.assert(status.body.includes('modo de agente no válido'), 'the refusal must be shown');
        await reloadAndReopenTab(ctx);
        ctx.assert((await select(ctx).inputValue()) === 'chat', 'the stored mode must not change');
      },
    },
  ],
};
