// end2end/go/areas/agent_modes/agent_settings_session.e2e.cjs
// The sign-in slots of the agent card (Configuración > Terminal) through a morph refresh of the card (AGENTS.md 3.5).
// The settings-changed event refreshes the card with morph:outerHTML; a refresh must keep the state of both slots on the page,
// not leave them blank until a reload. The card refresh is sent the way the event sends it (htmx.ajax with the same swap).
// Nothing is signed in or out here: the fakes stand for claude and codex (run_go.sh).
module.exports = {
  name: 'agent_settings_session',
  tests: [
    {
      name: 'Un refresco morph de la tarjeta de agente mantiene el estado de las dos sesiones de la CLI',
      fn: async (ctx) => {
        await ctx.goto('/settings/terminal');
        await ctx.page.waitForFunction(
          () => ['#agent-session-codex', '#agent-session-claude'].every((id) => document.querySelector(`${id} .badge`)),
          null,
          { timeout: 20000 },
        );
        // The listener waits for the card itself: a settle of another element must not consume it.
        const refreshed = await ctx.page.evaluate(async () => {
          const settled = new Promise((resolve) => {
            document.body.addEventListener('htmx:afterSettle', (e) => {
              if (e.detail?.elt?.id === 'agent-runtime-card' || e.target?.id === 'agent-runtime-card') resolve(true);
            });
          });
          htmx.ajax('GET', '/agent-settings/runtime-card', { target: '#agent-runtime-card', swap: 'morph:outerHTML' });
          return Promise.race([settled, new Promise((resolve) => setTimeout(() => resolve(false), 5000))]);
        });
        // A refresh that never settles is a failure: the check below would otherwise pass on the slots the page already had.
        ctx.assert(refreshed === true, 'el refresco de la tarjeta de agente nunca llegó: no hubo htmx:afterSettle sobre #agent-runtime-card');
        // A refresh that a slot starts itself would show here too: give it time to land before the check.
        await ctx.page.waitForTimeout(1000);
        const filled = await ctx.page.evaluate(() =>
          ['#agent-session-codex', '#agent-session-claude'].map((id) => Boolean(document.querySelector(`${id} .badge`))),
        );
        ctx.assert(
          filled.every(Boolean),
          `tras el refresco morph de la tarjeta hay sesiones vacías (codex, claude): ${JSON.stringify(filled)}`,
        );
      },
    },
  ],
};
