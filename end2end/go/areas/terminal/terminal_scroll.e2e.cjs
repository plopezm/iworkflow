// end2end/go/areas/terminal/terminal_scroll.e2e.cjs
// Go-mode e2e of the mouse wheel in the terminal. Full-screen TUIs (pi, claude, vim...) must be
// scrollable from the browser. Three cases are checked against the real PTY:
//   1. normal buffer: the wheel scrolls the xterm scrollback;
//   2. alternate screen with mouse reporting on: the wheel reaches the program as SGR mouse reports;
//   3. alternate screen without mouse reporting: the wheel reaches the program as cursor keys.
// The programs are tiny shell snippets (printf + stty + cat -v), so no TUI binary is needed.
const { openWorkspaceTerminal, run, screenHas } = require('./terminal.e2e.cjs').helpers;

const tag = Date.now().toString();

// Moves the pointer over the terminal and turns the wheel `deltaY` pixels (negative scrolls up).
async function wheel(page, deltaY) {
  const box = await page.locator('.xterm-screen').first().boundingBox();
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.wheel(0, deltaY);
}

// Runs a program that puts the tty in non-canonical mode (so each report reaches `cat -v` at once),
// enters the alternate screen with `modes`, and echoes what it reads with the ESC byte shown as ^[.
async function startEchoTui(page, modes) {
  await run(page, `stty -icanon -echo; printf '\\033[?1049h${modes}'; printf READY; cat -v`);
  await screenHas(page, 'READY');
}

// First visible line of the screen as a number. `seq` prints one number per line, so this tells where
// the viewport is. xterm 6 scrolls through its own scrollable element, so .xterm-viewport.scrollTop
// does not move and cannot be used.
async function firstVisibleNumber(page) {
  const text = await page.locator('.xterm-rows').first().innerText();
  const first = text.split('\n').map((line) => line.trim()).find((line) => /^\d+$/.test(line));
  return first === undefined ? NaN : Number(first);
}

async function waitForFirstLine(page, predicate, description) {
  const start = Date.now();
  let last = NaN;
  while (Date.now() - start < 5000) {
    last = await firstVisibleNumber(page);
    if (predicate(last)) return last;
    await new Promise((r) => setTimeout(r, 150));
  }
  throw new Error(`${description} (first visible line: ${last})`);
}

// Drags one finger vertically over the terminal container with synthetic touch events (the same
// events a phone sends), from `fromY` to `toY` in `steps` moves. A drag towards the top (toY < fromY)
// is a swipe up, which scrolls the content down (wheel down).
async function touchDrag(page, fromY, toY, steps = 8) {
  await page.evaluate(async ([from, to, n]) => {
    const el = document.querySelector('[data-terminal-session]');
    const rect = el.querySelector('.xterm-screen').getBoundingClientRect();
    const x = rect.left + rect.width / 2;
    const touch = (y) => new Touch({ identifier: 1, target: el, clientX: x, clientY: rect.top + y });
    const fire = (type, y, list) => el.dispatchEvent(new TouchEvent(type, {
      touches: list ? [touch(y)] : [], changedTouches: [touch(y)], bubbles: true, cancelable: true,
    }));
    fire('touchstart', from, true);
    for (let i = 1; i <= n; i++) {
      fire('touchmove', from + ((to - from) * i) / n, true);
      await new Promise((r) => setTimeout(r, 16));
    }
    fire('touchend', to, false);
  }, [fromY, toY, steps]);
}

module.exports = {
  name: 'terminal_scroll',
  tests: [
    {
      name: 'normal buffer: the wheel scrolls the scrollback up and down',
      fn: async (ctx) => {
        await openWorkspaceTerminal(ctx, `scroll-normal-${tag}`);
        await run(ctx.page, "seq 1 400; printf 'SCROLL_%s\\n' DONE");
        // The typed text is `SCROLL_%s`, so `SCROLL_DONE` only appears once `seq` has finished.
        await screenHas(ctx.page, 'SCROLL_DONE');
        const bottom = await firstVisibleNumber(ctx.page);
        ctx.assert(bottom > 1, `the screen should show the tail of the output (first line ${bottom})`);
        await wheel(ctx.page, -600);
        const up = await waitForFirstLine(ctx.page, (n) => n < bottom, 'the wheel up should show earlier lines');
        await wheel(ctx.page, 600);
        await waitForFirstLine(ctx.page, (n) => n > up, 'the wheel down should show later lines');
      },
    },
    {
      name: 'normal buffer + mouse reporting (pi): the wheel still scrolls the scrollback',
      fn: async (ctx) => {
        await openWorkspaceTerminal(ctx, `scroll-pi-${tag}`);
        // pi keeps the normal buffer but turns mouse reporting on: the wheel must not be swallowed.
        await run(
          ctx.page,
          "printf '\\033[?1000h\\033[?1002h\\033[?1003h\\033[?1006h'; seq 1 400; printf 'SCROLL_%s\\n' DONE",
        );
        await screenHas(ctx.page, 'SCROLL_DONE');
        const bottom = await firstVisibleNumber(ctx.page);
        ctx.assert(bottom > 1, `the screen should show the tail of the output (first line ${bottom})`);
        await wheel(ctx.page, -600);
        const up = await waitForFirstLine(ctx.page, (n) => n < bottom, 'the wheel up should show earlier lines');
        await wheel(ctx.page, 600);
        await waitForFirstLine(ctx.page, (n) => n > up, 'the wheel down should show later lines');
      },
    },
    {
      name: 'alternate screen + mouse reporting: the wheel reaches the program as SGR mouse reports',
      fn: async (ctx) => {
        await openWorkspaceTerminal(ctx, `scroll-mouse-${tag}`);
        // The mode set pi's TUI enables (measured): any-motion tracking (1003) included.
        await startEchoTui(ctx.page, '\\033[?1000h\\033[?1002h\\033[?1003h\\033[?1004h\\033[?1006h');
        await wheel(ctx.page, -300);
        // Button 64 is "wheel up" in the SGR encoding.
        await screenHas(ctx.page, '^[[<64;');
        await wheel(ctx.page, 300);
        await screenHas(ctx.page, '^[[<65;');
      },
    },
    {
      name: 'alternate screen without mouse reporting: the wheel reaches the program as cursor keys',
      fn: async (ctx) => {
        await openWorkspaceTerminal(ctx, `scroll-keys-${tag}`);
        await startEchoTui(ctx.page, '');
        await wheel(ctx.page, -300);
        await screenHas(ctx.page, '^[');
        const text = await ctx.page.locator('.xterm-rows').first().innerText();
        ctx.assert(/\^\[[\[O]A/.test(text), `expected up-arrow keys, screen: ${text.slice(-200)}`);
      },
    },
    {
      name: 'alternate screen + mouse reporting: a touch drag reaches the program as mouse reports',
      fn: async (ctx) => {
        await openWorkspaceTerminal(ctx, `scroll-touch-${tag}`);
        await startEchoTui(ctx.page, '\\033[?1000h\\033[?1002h\\033[?1003h\\033[?1004h\\033[?1006h');
        // Finger moves down: earlier content, wheel up (button 64).
        await touchDrag(ctx.page, 40, 200);
        await screenHas(ctx.page, '^[[<64;');
        // Finger moves up: later content, wheel down (button 65).
        await touchDrag(ctx.page, 200, 40);
        await screenHas(ctx.page, '^[[<65;');
      },
    },
    {
      name: 'reconnect after a long session keeps the alternate screen and mouse reporting of the program',
      fn: async (ctx) => {
        await openWorkspaceTerminal(ctx, `scroll-replay-${tag}`);
        // The program sets its modes once at start, then prints more than the 1 MB the server keeps
        // for replay, so the sequences that set the modes are gone from the replayed output.
        await run(
          ctx.page,
          "stty -icanon -echo; printf '\\033[?1049h\\033[?1000h\\033[?1006h'; " +
            "head -c 1500000 /dev/zero | tr '\\\\0' 'x' | fold -w 100; printf 'READ%s' Y; cat -v",
        );
        await screenHas(ctx.page, 'READY', 1, 30000);
        // A reload attaches again to the live session, as a phone does when it wakes up.
        await ctx.page.reload({ waitUntil: 'domcontentloaded' });
        await ctx.page.locator('.xterm-helper-textarea').waitFor({ state: 'attached', timeout: 15000 });
        await screenHas(ctx.page, 'READY', 1, 30000);
        await wheel(ctx.page, -300);
        await screenHas(ctx.page, '^[[<64;');
      },
    },
  ],
};
