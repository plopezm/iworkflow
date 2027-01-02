// end2end/go/areas/task_lifecycle/task_multi_lifecycle.e2e.cjs
// Lifecycle of a task through the UI, verified on disk with git and on the process table (T4 of
// odd/tasks/multi-project-tasks.md). Mono tasks use one repo; multi tasks use two real repos (primary on main, extra on
// develop) and one container folder with a worktree per repo:
//   - mono discard / reset (chat mode): Descartar and Restablecer remove the worktree and the task branch; Restablecer
//     returns the task to Backlog with its title and it starts again from the UI.
//   - multi discard: Descartar removes the container and both worktrees, deletes the task branch in both repos, and an
//     uncommitted file of one worktree reaches no base branch.
//   - multi reset: Restablecer removes the container, both worktrees and both branches; the task keeps its extra project
//     (develop) and starting it again rebuilds the container with two worktrees.
//   - multi discard then reset: Restablecer is offered on the discarded task and returns it to Backlog without error.
//   - multi finish + merge: Finalizar commits every repo once on the task branch; Merge integrates each repo into its
//     own base branch (main of the primary, develop of the extra), and removes the container, the worktrees and the branch.
//   - terminal mode (view mode "terminal", the agent runs in a PTY session of the terminal module): Descartar and
//     Restablecer also end the agent process (no process with its folder as cwd or in its command line is left), release
//     the terminal session (it is not listed under /terminals), and a restarted task opens a new session. In a multi
//     task the agent starts with the container as cwd. A session whose program already ended on its own is released too.
// The agents are the fake ones of run_go.sh (IWF_PI_BIN / IWF_CLAUDE_BIN). Nothing here calls a real model. Spanish UI
// (the harness language cookie). Confirm dialogs are accepted by the harness. Screenshots go to SMOKE_SCREENSHOT_DIR
// under fixed names lifecycle-NN-*.png; each capture prints its path.
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');
const H = require('../../_task_creation_helpers.cjs');

const { CREATE, projectBranch } = H;

// Runs git in a repo (or worktree) and returns its trimmed stdout; throws when git fails.
function git(repo, ...args) {
  return execFileSync('git', ['-C', repo, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
}

// True when git succeeds. Used for questions git answers with its exit code (ancestry, existence).
function gitOk(repo, ...args) {
  try {
    execFileSync('git', ['-C', repo, ...args], { stdio: 'ignore' });
    return true;
  } catch {
    return false;
  }
}

const isAncestor = (repo, ancestor, descendant) => gitOk(repo, 'merge-base', '--is-ancestor', ancestor, descendant);
const branchExists = (repo, branch) => gitOk(repo, 'rev-parse', '--verify', '--quiet', `refs/heads/${branch}`);
const commitCount = (repo, range) => Number(git(repo, 'rev-list', '--count', range));
const objectExists = (repo, rev) => gitOk(repo, 'cat-file', '-e', rev);

// Every entry of `git worktree list`, the main checkout included.
function worktreeEntries(repo) {
  return git(repo, 'worktree', 'list', '--porcelain').split('\n').filter((line) => line.startsWith('worktree ')).length;
}

// Waits until the first worktree of the task shows up on disk for the repo, and returns it ({ path, branch }).
async function taskWorktreeOf(repo) {
  return H.waitFor(() => {
    const found = H.taskWorktreesOf(repo.dir);
    return found.length > 0 ? found[0] : null;
  }, `worktree de la tarea en ${repo.name}`);
}

// Processes whose working directory or command line is under `dir` (the task folder), read from /proc.
// Each entry is { pid, cwd, cmd }. A process whose cwd was removed reads as "<path> (deleted)" and still matches.
function procsUnder(dir) {
  const real = H.realOr(dir);
  const found = [];
  for (const entry of fs.readdirSync('/proc')) {
    if (!/^\d+$/.test(entry)) continue;
    let cwd = '';
    let cmd = '';
    try { cwd = fs.readlinkSync(`/proc/${entry}/cwd`); } catch { /* exited, zombie or not ours */ }
    try { cmd = fs.readFileSync(`/proc/${entry}/cmdline`, 'utf8').replace(/\0/g, ' ').trim(); } catch { /* exited */ }
    const inCwd = cwd === real || cwd.startsWith(real + path.sep) || cwd.startsWith(real + ' (deleted)');
    if (inCwd || cmd.includes(real)) found.push({ pid: Number(entry), cwd, cmd });
  }
  return found;
}

// Waits until no process of the task folder is left. Returns the leftovers when the wait gives up, for the message.
async function waitNoProcs(ctx, dir, label) {
  const end = Date.now() + 20000;
  let left = procsUnder(dir);
  while (left.length > 0 && Date.now() < end) {
    await H.sleep(300);
    left = procsUnder(dir);
  }
  ctx.assert(left.length === 0, `${label}: sigue vivo el proceso del agente: ${JSON.stringify(left)}`);
}

// The terminal session of the task page (data-terminal-session holds its id). Waits until the terminal is rendered.
async function terminalSessionOf(ctx) {
  await ctx.page.waitForFunction(() => document.querySelector('[data-terminal-session]') !== null, null, { timeout: 30000 });
  return ctx.page.locator('[data-terminal-session]').first().getAttribute('data-terminal-session');
}

// Waits until the task page shows a terminal session other than `previous` (a restarted task opens a new one).
async function waitNewSession(ctx, previous) {
  const end = Date.now() + 25000;
  for (;;) {
    const id = await ctx.page.locator('[data-terminal-session]').first().getAttribute('data-terminal-session').catch(() => null);
    if (id && id !== previous) return id;
    if (Date.now() > end) throw new Error(`no aparece una sesión nueva distinta de ${previous}`);
    await H.sleep(300);
  }
}

// True when the terminal list (/terminals) still shows the session: its row links to /terminals/<session id>.
async function sessionListed(ctx, sessionId) {
  await ctx.goto('/terminals');
  return (await ctx.page.content()).includes(sessionId);
}

// Creates a mono-project task from the composer and starts it. Returns the id, the title, the repo and the worktree.
// With { terminal: true } the task runs in terminal mode.
async function startMonoTask(ctx, label, { terminal = false } = {}) {
  const repo = await H.registerRepo(ctx, `${label}-solo`);
  await H.openCreate(ctx, repo);
  const title = `${label}-${H.tag}`;
  await H.fillCreate(ctx, title, `${label} prompt ${H.tag}`, true);
  if (terminal) await ctx.page.locator(`${CREATE} select[name=view_mode]`).selectOption('terminal');
  await H.submitCreate(ctx);
  const id = await H.taskIdByTitle(ctx, title);
  await H.cardOutOfBacklog(ctx, id, title);
  const wt = await taskWorktreeOf(repo);
  ctx.assert(H.taskWorktreesOf(repo.dir).length === 1, `se esperaba un worktree de la tarea y hay ${H.taskWorktreesOf(repo.dir).length}`);
  ctx.assert(wt.branch.startsWith('iwf/') && H.headOf(wt.path) === wt.branch, `el worktree no está en la rama de la tarea: ${wt.branch}`);
  return { id, title, repo, wt };
}

// Creates a multi-project task from the composer: the primary is the workspace of the board, the extra one is an
// editable project on its develop branch. Returns the ids and the disk locations once the task has left the backlog.
async function startMultiTask(ctx, label, { terminal = false } = {}) {
  const primary = await H.registerRepo(ctx, `${label}-main`);
  const extra = await H.registerRepo(ctx, `${label}-develop`, { develop: true });
  await H.openCreate(ctx, primary);
  const idExtra = await H.workspaceId(ctx, extra.name);
  ctx.assert(idExtra, `el proyecto adicional ${extra.name} no aparece en el select de la nueva tarea`);

  const filter = ctx.page.locator(`${CREATE} [data-related-filter]`);
  await H.openPicker(ctx);
  await filter.fill(extra.name);
  await H.chooseMode(ctx, idExtra, 'edit');
  await filter.fill('');
  await H.closePicker(ctx);
  await H.branchCombo(ctx, idExtra).waitFor({ state: 'visible', timeout: 10000 });
  await projectBranch(ctx, idExtra).locator('option[value="develop"]').waitFor({ state: 'attached', timeout: 10000 });
  await H.pickBranch(ctx, idExtra, 'develop');
  ctx.assert((await projectBranch(ctx, idExtra).inputValue()) === 'develop', 'la rama base del adicional no quedó en develop');

  const title = `${label}-${H.tag}`;
  await H.fillCreate(ctx, title, `${label} prompt ${H.tag}`, true);
  if (terminal) await ctx.page.locator(`${CREATE} select[name=view_mode]`).selectOption('terminal');
  await H.submitCreate(ctx);
  const id = await H.taskIdByTitle(ctx, title);
  await H.cardOutOfBacklog(ctx, id, title);

  const primaryWt = await taskWorktreeOf(primary);
  const extraWt = await taskWorktreeOf(extra);
  const container = path.dirname(primaryWt.path);
  ctx.assert(container === path.dirname(extraWt.path), `los worktrees no comparten contenedor: ${primaryWt.path} / ${extraWt.path}`);
  ctx.assert(primaryWt.branch === extraWt.branch && primaryWt.branch.startsWith('iwf/'),
    `las ramas de la tarea no coinciden: ${primaryWt.branch} / ${extraWt.branch}`);
  ctx.assert(fs.existsSync(path.join(extraWt.path, 'develop.txt')), 'el worktree del adicional no parte de develop');
  return { id, title, primary, extra, primaryWt, extraWt, container };
}

// Opens the Actions tab of the task page and presses Restablecer (its confirm is accepted by the harness). The button
// lives in the collapsed danger zone. Waits until the task offers "Iniciar" again, the state of a backlog task.
async function resetFromActions(ctx) {
  const page = ctx.page;
  await page.getByRole('tab', { name: 'Acciones' }).first().click();
  await H.sleep(300);
  if (!(await page.getByRole('button', { name: 'Restablecer' }).isVisible().catch(() => false))) {
    await page.getByText(/Zona de peligro/i).first().click();
  }
  await page.getByRole('button', { name: 'Restablecer' }).click();
  await page.getByRole('button', { name: 'Iniciar' }).first().waitFor({ timeout: 20000 });
  const shown = await page.locator('.error-text:visible, [role="alert"]:visible').evaluateAll((els) => els.map((e) => `${e.tagName}.${e.className}: ${e.textContent.trim().slice(0, 120)}`));
  ctx.assert(shown.length === 0, `Restablecer mostró un error en la pantalla: ${JSON.stringify(shown)}`);
}

// Waits until the mono task's worktree and branch are gone from disk, and checks that the repo lists only its main checkout.
async function assertMonoGone(ctx, s, label) {
  await H.waitFor(() => H.taskWorktreesOf(s.repo.dir).length === 0, `${label}: worktree retirado`);
  ctx.assert(!fs.existsSync(s.wt.path), `${label}: la carpeta del worktree sigue en disco: ${s.wt.path}`);
  ctx.assert(worktreeEntries(s.repo.dir) === 1, `${label}: el repo lista ${worktreeEntries(s.repo.dir)} worktrees, solo debe quedar el principal`);
  ctx.assert(!branchExists(s.repo.dir, s.wt.branch), `${label}: la rama de la tarea sigue en el repo`);
}

// Waits until the container and both worktrees are gone from disk and checks that each repo lists only its main checkout.
async function assertGoneFromDisk(ctx, s, label) {
  await H.waitFor(() => !fs.existsSync(s.container), `${label}: contenedor retirado del disco`);
  ctx.assert(!fs.existsSync(s.container), `${label}: la carpeta del contenedor sigue en disco: ${s.container}`);
  ctx.assert(!fs.existsSync(s.primaryWt.path), `${label}: el worktree del principal sigue en disco: ${s.primaryWt.path}`);
  ctx.assert(!fs.existsSync(s.extraWt.path), `${label}: el worktree del adicional sigue en disco: ${s.extraWt.path}`);
  ctx.assert(worktreeEntries(s.primary.dir) === 1, `${label}: el principal lista ${worktreeEntries(s.primary.dir)} worktrees, solo debe quedar el principal`);
  ctx.assert(worktreeEntries(s.extra.dir) === 1, `${label}: el adicional lista ${worktreeEntries(s.extra.dir)} worktrees, solo debe quedar el principal`);
  ctx.assert(!branchExists(s.primary.dir, s.primaryWt.branch), `${label}: la rama de la tarea sigue en el principal`);
  ctx.assert(!branchExists(s.extra.dir, s.extraWt.branch), `${label}: la rama de la tarea sigue en el adicional`);
}

// After a discard the card leaves the board: the default view shows no card of the task (it is done). Under
// "Mostrar terminadas" the done card is listed; its text is logged as observed (the status label is not asserted,
// the spec only requires that the card disappears or shows discarded). The board shot is taken before the toggle.
async function assertDiscardedOnBoard(ctx, id, ws, shotName) {
  await H.openBoard(ctx, ws.name);
  const card = ctx.page.locator(`[data-stage]:has(a[href*="/tasks/${id}"]), [data-stage][data-task-id="${id}"]`);
  ctx.assert((await ctx.page.locator(`[data-stage="backlog"][data-task-id="${id}"]`).count()) === 0,
    'la tarea descartada sigue en Backlog');
  await H.shot(ctx, shotName);
  const present = (await card.count()) > 0;
  const visibleByDefault = present && (await card.first().isVisible());
  const leftText = visibleByDefault ? (await card.first().innerText()).replace(/\s+/g, ' ') : '';
  ctx.assert(!visibleByDefault, `la tarjeta descartada sigue visible en el tablero por defecto: ${leftText}`);
  await ctx.page.getByText('Mostrar terminadas').first().click();
  await card.first().waitFor({ state: 'visible', timeout: 15000 });
  const text = (await card.first().innerText()).replace(/\s+/g, ' ');
  console.log(`  [tablero] tarjeta descartada bajo "Mostrar terminadas": ${text}`);
  await H.shot(ctx, shotName.replace(/\.png$/, '-terminadas.png'));
}

module.exports = {
  name: 'task_multi_lifecycle',
  tests: [
    {
      name: 'mono discard: Descartar borra el worktree y la rama y la tarjeta queda descartada',
      fn: async (ctx) => {
        const s = await startMonoTask(ctx, 'life-mono-discard');
        await H.shot(ctx, 'lifecycle-01-mono-started.png');
        await ctx.goto(`/tasks/${s.id}`);
        await H.discardFromActions(ctx);
        await H.shot(ctx, 'lifecycle-02-mono-discarded.png');
        await assertMonoGone(ctx, s, 'mono discard');
        await assertDiscardedOnBoard(ctx, s.id, s.repo, 'lifecycle-03-mono-discarded-board.png');
      },
    },
    {
      name: 'mono reset: Restablecer borra worktree y rama, la tarea vuelve a Backlog y arranca de nuevo',
      fn: async (ctx) => {
        const s = await startMonoTask(ctx, 'life-mono-reset');
        await H.shot(ctx, 'lifecycle-04-mono-running.png');
        await ctx.goto(`/tasks/${s.id}`);
        await resetFromActions(ctx);
        await assertMonoGone(ctx, s, 'mono reset');
        await H.openBoard(ctx, s.repo.name);
        await H.cardInBacklog(ctx, s.id, s.title);
        await H.shot(ctx, 'lifecycle-05-mono-reset-backlog.png');

        // Starts again from the UI: a new worktree of the repo on a task branch.
        await ctx.goto(`/tasks/${s.id}`);
        await ctx.page.getByRole('button', { name: 'Iniciar' }).first().click();
        const again = await taskWorktreeOf(s.repo);
        ctx.assert(H.taskWorktreesOf(s.repo.dir).length === 1, 'al volver a iniciar no hay un único worktree');
        ctx.assert(again.branch.startsWith('iwf/') && H.headOf(again.path) === again.branch, 'el worktree de la nueva ejecución no está en la rama de la tarea');
        await H.shot(ctx, 'lifecycle-06-mono-restarted.png');
      },
    },
    {
      name: 'multi discard: Descartar borra el contenedor y los dos worktrees y el fichero sin commit no llega a ninguna base',
      fn: async (ctx) => {
        const s = await startMultiTask(ctx, 'life-multi-discard');
        await H.shot(ctx, 'lifecycle-07-multi-started.png');
        const { primary, extra, extraWt } = s;
        const uncommitted = `uncommitted-${H.tag}.txt`;
        fs.writeFileSync(path.join(extraWt.path, uncommitted), `sin commit ${H.tag}\n`);
        const mainBefore = git(primary.dir, 'rev-parse', 'main');
        const developBefore = git(extra.dir, 'rev-parse', 'develop');
        ctx.assert(commitCount(extra.dir, `develop..${extraWt.branch}`) === 0,
          'la tarea tiene commits antes de Descartar y debía estar sin commitear');

        await ctx.goto(`/tasks/${s.id}`);
        await H.discardFromActions(ctx);
        await H.shot(ctx, 'lifecycle-08-multi-discarded.png');

        await assertGoneFromDisk(ctx, s, 'multi discard');
        ctx.assert(git(primary.dir, 'rev-parse', 'main') === mainBefore, 'Descartar movió la rama main del principal');
        ctx.assert(git(extra.dir, 'rev-parse', 'develop') === developBefore, 'Descartar movió la rama develop del adicional');
        // The uncommitted file is in no commit of any ref of either repo.
        ctx.assert(git(primary.dir, 'rev-list', '--all', '--', uncommitted) === '', 'el fichero sin commit aparece en algún commit del principal');
        ctx.assert(git(extra.dir, 'rev-list', '--all', '--', uncommitted) === '', 'el fichero sin commit aparece en algún commit del adicional');
        await assertDiscardedOnBoard(ctx, s.id, primary, 'lifecycle-09-multi-discarded-board.png');
      },
    },
    {
      name: 'multi reset: Restablecer borra contenedor, worktrees y ramas; la tarea vuelve a Backlog con su proyecto adicional',
      fn: async (ctx) => {
        const s = await startMultiTask(ctx, 'life-multi-reset');
        await ctx.goto(`/tasks/${s.id}`);
        await resetFromActions(ctx);
        await assertGoneFromDisk(ctx, s, 'multi reset');
        await H.openBoard(ctx, s.primary.name);
        await H.cardInBacklog(ctx, s.id, s.title);
        await H.shot(ctx, 'lifecycle-10-multi-reset-backlog.png');

        // The task keeps its extra project: starting it again rebuilds the container with two worktrees, extra on develop.
        await ctx.goto(`/tasks/${s.id}`);
        await ctx.page.getByRole('button', { name: 'Iniciar' }).first().click();
        const primaryWt = await taskWorktreeOf(s.primary);
        const extraWt = await taskWorktreeOf(s.extra);
        ctx.assert(path.dirname(primaryWt.path) === path.dirname(extraWt.path), 'al volver a iniciar los worktrees no comparten contenedor');
        ctx.assert(fs.existsSync(path.join(extraWt.path, 'develop.txt')), 'al volver a iniciar el adicional no parte de develop');
        ctx.assert(branchExists(s.primary.dir, primaryWt.branch) && branchExists(s.extra.dir, extraWt.branch),
          'al volver a iniciar falta la rama de la tarea en algún repo');
        await H.shot(ctx, 'lifecycle-11-multi-restarted.png');
      },
    },
    {
      name: 'multi discard then reset: Restablecer de una tarea descartada la devuelve a Backlog sin error',
      fn: async (ctx) => {
        const s = await startMultiTask(ctx, 'life-multi-dr');
        await ctx.goto(`/tasks/${s.id}`);
        await H.discardFromActions(ctx);
        await assertGoneFromDisk(ctx, s, 'discard antes de reset');
        await H.shot(ctx, 'lifecycle-12-discarded-before-reset.png');

        await ctx.goto(`/tasks/${s.id}`);
        await resetFromActions(ctx);
        await assertGoneFromDisk(ctx, s, 'reset tras descartar');
        await H.openBoard(ctx, s.primary.name);
        await H.cardInBacklog(ctx, s.id, s.title);
        await H.shot(ctx, 'lifecycle-13-discard-then-reset-backlog.png');
      },
    },
    {
      name: 'multi finish + merge: Finalizar comitea cada repo una vez y Merge integra cada uno en su rama base',
      fn: async (ctx) => {
        const s = await startMultiTask(ctx, 'life-multi-merge');
        const { primary, extra, primaryWt, extraWt } = s;
        const filePrimary = `primary-${H.tag}.txt`;
        const fileExtra = `extra-${H.tag}.txt`;
        fs.writeFileSync(path.join(primaryWt.path, filePrimary), `primary ${H.tag}\n`);
        fs.writeFileSync(path.join(extraWt.path, fileExtra), `extra ${H.tag}\n`);

        // Finish through the UI: the page reports the review state, and each repo gets exactly one commit.
        await H.finishTask(ctx, s.id);
        await H.shot(ctx, 'lifecycle-14-multi-finished.png');

        const taskPrimary = git(primary.dir, 'rev-parse', primaryWt.branch);
        const taskExtra = git(extra.dir, 'rev-parse', extraWt.branch);
        ctx.assert(commitCount(primary.dir, `main..${primaryWt.branch}`) === 1,
          `el principal debe tener un commit sobre main y tiene ${commitCount(primary.dir, `main..${primaryWt.branch}`)}`);
        ctx.assert(commitCount(extra.dir, `develop..${extraWt.branch}`) === 1,
          `el adicional debe tener un commit sobre develop y tiene ${commitCount(extra.dir, `develop..${extraWt.branch}`)}`);
        ctx.assert(git(primary.dir, 'log', '-1', '--format=%s', primaryWt.branch) === `pi: ${s.title}`,
          `el commit del principal no es "pi: ${s.title}": ${git(primary.dir, 'log', '-1', '--format=%s', primaryWt.branch)}`);
        ctx.assert(git(extra.dir, 'log', '-1', '--format=%s', extraWt.branch) === `pi: ${s.title}`,
          `el commit del adicional no es "pi: ${s.title}": ${git(extra.dir, 'log', '-1', '--format=%s', extraWt.branch)}`);
        ctx.assert(git(primary.dir, 'diff-tree', '--no-commit-id', '--name-only', '-r', primaryWt.branch) === filePrimary,
          'el commit del principal no contiene solo su fichero');
        ctx.assert(git(extra.dir, 'diff-tree', '--no-commit-id', '--name-only', '-r', extraWt.branch) === fileExtra,
          'el commit del adicional no contiene solo su fichero');
        ctx.assert(git(primaryWt.path, 'status', '--porcelain') === '', 'quedan cambios sin commit en el principal tras Finalizar');
        ctx.assert(git(extraWt.path, 'status', '--porcelain') === '', 'quedan cambios sin commit en el adicional tras Finalizar');

        // Merge through the UI: the button of the Actions tab integrates every repo.
        await ctx.page.getByRole('tab', { name: 'Acciones' }).first().click();
        await H.sleep(300);
        await ctx.page.getByRole('button', { name: 'Merge' }).click();
        await ctx.page.getByText('Integrada en la rama base.').first().waitFor({ timeout: 30000 });
        await ctx.page.getByRole('button', { name: 'Merge' }).waitFor({ state: 'detached', timeout: 15000 });
        await H.shot(ctx, 'lifecycle-15-multi-merged.png');

        // On disk: each base branch contains the task commit and the file of its own repo, and not the other's.
        ctx.assert(isAncestor(primary.dir, taskPrimary, 'main'), 'el commit de la tarea no está en main del principal');
        ctx.assert(isAncestor(extra.dir, taskExtra, 'develop'), 'el commit de la tarea no está en develop del adicional');
        ctx.assert(git(primary.dir, 'show', `main:${filePrimary}`) === `primary ${H.tag}`, `main no contiene ${filePrimary}`);
        ctx.assert(git(extra.dir, 'show', `develop:${fileExtra}`) === `extra ${H.tag}`, `develop no contiene ${fileExtra}`);
        ctx.assert(!objectExists(primary.dir, `main:${fileExtra}`), `main del principal contiene ${fileExtra} (fichero del adicional)`);
        ctx.assert(!objectExists(extra.dir, `develop:${filePrimary}`), `develop del adicional contiene ${filePrimary} (fichero del principal)`);
        ctx.assert(git(primary.dir, 'rev-parse', '--abbrev-ref', 'HEAD') === 'main', 'el principal no quedó en main');
        ctx.assert(git(extra.dir, 'rev-parse', '--abbrev-ref', 'HEAD') === 'main', 'el adicional no quedó en main');

        await assertGoneFromDisk(ctx, s, 'merge');

        // The merged task is on the board under "Mostrar terminadas".
        await H.openBoard(ctx, primary.name);
        await ctx.page.getByText('Mostrar terminadas').first().click();
        const card = ctx.page.locator(`[data-stage]:has(a[href*="/tasks/${s.id}"]), [data-stage][data-task-id="${s.id}"]`).first();
        await card.waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert((await card.innerText()).includes(s.title), 'la tarjeta integrada no muestra el título');
        await H.shot(ctx, 'lifecycle-16-multi-merged-board.png');
      },
    },
    {
      name: 'terminal mono discard: Descartar mata el agente, libera la sesión de terminal y borra worktree y rama',
      fn: async (ctx) => {
        const s = await startMonoTask(ctx, 'life-term-mono-discard', { terminal: true });
        await ctx.goto(`/tasks/${s.id}`);
        const sid = await terminalSessionOf(ctx);
        const procs = await H.waitFor(() => { const p = procsUnder(s.wt.path); return p.length > 0 ? p : null; }, 'proceso del agente en el worktree');
        ctx.assert(procs.some((p) => p.cwd === H.realOr(s.wt.path)), `el agente no tiene el worktree como cwd: ${JSON.stringify(procs)}`);
        await H.shot(ctx, 'lifecycle-17-terminal-mono-running.png');

        await ctx.goto(`/tasks/${s.id}`);
        await H.discardFromActions(ctx);
        await H.shot(ctx, 'lifecycle-18-terminal-mono-discarded.png');

        await assertMonoGone(ctx, s, 'terminal mono discard');
        await waitNoProcs(ctx, s.wt.path, 'terminal mono discard');
        ctx.assert(!(await sessionListed(ctx, sid)), `la sesión ${sid} sigue en /terminals tras Descartar`);
        await H.shot(ctx, 'lifecycle-19-terminal-mono-sessions-after.png');
      },
    },
    {
      name: 'terminal mono reset: Restablecer mata el agente, libera la sesión y al volver a iniciar abre una sesión limpia',
      fn: async (ctx) => {
        const s = await startMonoTask(ctx, 'life-term-mono-reset', { terminal: true });
        await ctx.goto(`/tasks/${s.id}`);
        const sid = await terminalSessionOf(ctx);
        const before = await H.waitFor(() => { const p = procsUnder(s.wt.path); return p.length > 0 ? p : null; }, 'proceso del agente en el worktree');
        await H.shot(ctx, 'lifecycle-20-terminal-mono-running.png');

        await ctx.goto(`/tasks/${s.id}`);
        await resetFromActions(ctx);
        await H.shot(ctx, 'lifecycle-21-terminal-mono-reset.png');
        await assertMonoGone(ctx, s, 'terminal mono reset');
        await waitNoProcs(ctx, s.wt.path, 'terminal mono reset');
        ctx.assert(!(await sessionListed(ctx, sid)), `la sesión ${sid} sigue en /terminals tras Restablecer`);
        await H.openBoard(ctx, s.repo.name);
        await H.cardInBacklog(ctx, s.id, s.title);

        // Starting again opens a new session on a new worktree; no process or session of the old one is reused.
        await ctx.goto(`/tasks/${s.id}`);
        await ctx.page.getByRole('button', { name: 'Iniciar' }).first().click();
        const again = await taskWorktreeOf(s.repo);
        const newSid = await waitNewSession(ctx, sid);
        ctx.assert(newSid !== sid, 'la sesión tras volver a iniciar es la anterior');
        const procsAgain = await H.waitFor(() => { const p = procsUnder(again.path); return p.length > 0 ? p : null; }, 'proceso del agente tras volver a iniciar');
        ctx.assert(!procsAgain.some((p) => before.some((b) => b.pid === p.pid)), 'el agente nuevo reutiliza un proceso del anterior');
        await H.shot(ctx, 'lifecycle-22-terminal-mono-restarted.png');
      },
    },
    {
      name: 'terminal multi discard: el agente arranca en el contenedor y Descartar mata el proceso y libera la sesión',
      fn: async (ctx) => {
        const s = await startMultiTask(ctx, 'life-term-multi-discard', { terminal: true });
        await ctx.goto(`/tasks/${s.id}`);
        const sid = await terminalSessionOf(ctx);
        const procs = await H.waitFor(() => { const p = procsUnder(s.container).filter((x) => x.cwd === H.realOr(s.container)); return p.length > 0 ? p : null; },
          'proceso del agente con cwd = contenedor');
        ctx.assert(procs.length > 0, 'el agente de la tarea multi no tiene el contenedor como cwd');
        await H.shot(ctx, 'lifecycle-23-terminal-multi-running.png');

        await ctx.goto(`/tasks/${s.id}`);
        await H.discardFromActions(ctx);
        await H.shot(ctx, 'lifecycle-24-terminal-multi-discarded.png');

        await assertGoneFromDisk(ctx, s, 'terminal multi discard');
        await waitNoProcs(ctx, s.container, 'terminal multi discard');
        ctx.assert(!(await sessionListed(ctx, sid)), `la sesión ${sid} sigue en /terminals tras Descartar`);
        await H.shot(ctx, 'lifecycle-25-terminal-multi-sessions-after.png');
      },
    },
    {
      name: 'terminal multi reset: Restablecer mata el agente del contenedor y al volver a iniciar abre sesión limpia en el contenedor',
      fn: async (ctx) => {
        const s = await startMultiTask(ctx, 'life-term-multi-reset', { terminal: true });
        await ctx.goto(`/tasks/${s.id}`);
        const sid = await terminalSessionOf(ctx);
        const before = await H.waitFor(() => { const p = procsUnder(s.container); return p.length > 0 ? p : null; }, 'proceso del agente en el contenedor');
        ctx.assert(before.some((p) => p.cwd === H.realOr(s.container)), `el agente no tiene el contenedor como cwd: ${JSON.stringify(before)}`);
        await H.shot(ctx, 'lifecycle-26-terminal-multi-running.png');

        await ctx.goto(`/tasks/${s.id}`);
        await resetFromActions(ctx);
        await H.shot(ctx, 'lifecycle-27-terminal-multi-reset.png');
        await assertGoneFromDisk(ctx, s, 'terminal multi reset');
        await waitNoProcs(ctx, s.container, 'terminal multi reset');
        ctx.assert(!(await sessionListed(ctx, sid)), `la sesión ${sid} sigue en /terminals tras Restablecer`);
        await H.openBoard(ctx, s.primary.name);
        await H.cardInBacklog(ctx, s.id, s.title);

        await ctx.goto(`/tasks/${s.id}`);
        await ctx.page.getByRole('button', { name: 'Iniciar' }).first().click();
        const primaryWt = await taskWorktreeOf(s.primary);
        const extraWt = await taskWorktreeOf(s.extra);
        const newContainer = path.dirname(primaryWt.path);
        ctx.assert(newContainer === path.dirname(extraWt.path), 'al volver a iniciar los worktrees no comparten contenedor');
        const newSid = await waitNewSession(ctx, sid);
        ctx.assert(newSid !== sid, 'la sesión tras volver a iniciar es la anterior');
        const procsAgain = await H.waitFor(() => { const p = procsUnder(newContainer).filter((x) => x.cwd === H.realOr(newContainer)); return p.length > 0 ? p : null; },
          'proceso del agente con cwd = contenedor tras volver a iniciar');
        ctx.assert(!procsAgain.some((p) => before.some((b) => b.pid === p.pid)), 'el agente nuevo reutiliza un proceso del anterior');
        await H.shot(ctx, 'lifecycle-28-terminal-multi-restarted.png');
      },
    },
    {
      name: 'terminal discard after its program ended: Descartar libera la sesión ya terminada y borra worktree y rama',
      fn: async (ctx) => {
        const s = await startMonoTask(ctx, 'life-term-ended', { terminal: true });
        await ctx.goto(`/tasks/${s.id}`);
        const sid = await terminalSessionOf(ctx);
        await H.waitFor(() => procsUnder(s.wt.path).length > 0, 'proceso del agente en el worktree');
        // The program ends on its own: Ctrl-D is the end of its input, and the fake agent leaves when its input ends.
        await ctx.page.locator('[data-terminal-session]').first().click();
        await ctx.page.keyboard.press('Control+d');
        await waitNoProcs(ctx, s.wt.path, 'programa terminado por su cuenta');
        await ctx.goto(`/tasks/${s.id}`);
        await H.shot(ctx, 'lifecycle-29-terminal-ended.png');
        ctx.assert(await sessionListed(ctx, sid), `la sesión ${sid} ya terminada no aparece en /terminals antes de Descartar`);

        await ctx.goto(`/tasks/${s.id}`);
        await H.discardFromActions(ctx);
        await H.shot(ctx, 'lifecycle-30-terminal-ended-discarded.png');
        await assertMonoGone(ctx, s, 'terminal ended discard');
        ctx.assert(!(await sessionListed(ctx, sid)), `la sesión ${sid} ya terminada sigue en /terminals tras Descartar`);
        await H.shot(ctx, 'lifecycle-31-terminal-ended-sessions-after.png');
      },
    },
  ],
};
