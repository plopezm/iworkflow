'use strict';

// Electron shell: starts the iworkflow server as a child process and shows it in a window.
// The server keeps its own network settings, so a phone can still reach it over the local
// network or Tailscale; closing the window only hides it and "Quit" stops the server.

const { app, BrowserWindow, Menu, Tray, dialog, nativeImage, shell } = require('electron');
const { execFileSync, spawn } = require('node:child_process');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const readline = require('node:readline');
const tls = require('node:tls');
const {
  buildServerEnv,
  extractAccessToken,
  extractListenAddr,
  isLocalHost,
  isLocalServerCertUrl,
  isRestartExit,
  isTrustedUrl,
  localHost,
  parseRegIwfHome,
  parseSiteAddr,
  serverArgs,
  serverBinaryName,
  windowUrl,
  isMoveProgress,
  isStartTimedOut,
} = require('./launcher');
const { transparencyOptions, isTranslucent, TRANSPARENT_PAGE_CSS } = require('./window-style');
const { startUpdater } = require('./updater');

const READY_TIMEOUT_MS = 60_000;
const POLL_INTERVAL_MS = 200;
const HANDSHAKE_TIMEOUT_MS = 2_000;
const STOP_GRACE_MS = 5_000;
const LOG_TAIL_LINES = 20;
const ICON_PATH = path.join(__dirname, '..', 'build', 'icon.png');
const APP_TITLE = 'iworkflow';
// The macOS menu bar is shorter than a Linux/Windows tray.
const TRAY_ICON_SIZE = process.platform === 'darwin' ? 18 : 22;

let server = null;
let mainWindow = null;
let tray = null;
let quitting = false;
let accessToken = null;
// Address the window may show; it changes when a restart moves the server to another port.
let serverAddr = null;
const logTail = [];

/** Directory holding the server binary and its `site/` folder. */
function serverDir() {
  if (process.env.IWF_SERVER_DIR) return process.env.IWF_SERVER_DIR;
  return app.isPackaged
    ? path.join(process.resourcesPath, 'server')
    : path.join(__dirname, '..', '..', 'dist');
}

function rememberLog(line) {
  logTail.push(line);
  if (logTail.length > LOG_TAIL_LINES) logTail.shift();
}

function isPortFree(addr) {
  return new Promise((resolve) => {
    const probe = net.createServer();
    probe.once('error', () => resolve(false));
    probe.listen({ port: addr.port, host: addr.host === '' ? undefined : addr.host }, () => {
      probe.close(() => resolve(true));
    });
  });
}

/** Readiness probe: the port answers. */
function canConnect(addr) {
  const host = localHost(addr);
  return addr.scheme !== 'http' && isLocalHost(host)
    ? canHandshake(host, addr.port)
    : canOpenSocket(host, addr.port);
}

function canOpenSocket(host, port) {
  return new Promise((resolve) => {
    const socket = net.connect({ port, host });
    socket.once('connect', () => {
      socket.destroy();
      resolve(true);
    });
    socket.once('error', () => resolve(false));
  });
}

/**
 * TLS handshake with the local server's self-signed certificate. Verification is relaxed for this one
 * probe socket only, and only for a loopback host; it is never relaxed for any other origin.
 */
function canHandshake(host, port) {
  return new Promise((resolve) => {
    const socket = tls.connect({ host, port, rejectUnauthorized: false });
    // A port that accepts the connection but never completes the handshake must not stall the readiness loop.
    socket.setTimeout(HANDSHAKE_TIMEOUT_MS, () => {
      socket.destroy();
      resolve(false);
    });
    socket.once('secureConnect', () => {
      socket.destroy();
      resolve(true);
    });
    socket.once('error', () => resolve(false));
    socket.once('close', () => resolve(false));
  });
}

/**
 * Trusts the self-signed certificate of the local server only: a certificate error is accepted for
 * loopback HTTPS on the exact port the server runs on. Every other error keeps Electron's default
 * rejection, so verification is never disabled globally.
 */
function trustLocalServerCertificate(event, url, callback) {
  if (!isLocalServerCertUrl(url, serverAddr)) return;
  event.preventDefault();
  callback(true);
}

// Last progress line of a data folder move: the server is busy copying, not stuck.
let lastMoveProgress = 0;

async function waitUntilReady(addr) {
  const startedAt = Date.now();
  while (!isStartTimedOut(Date.now(), startedAt, lastMoveProgress, READY_TIMEOUT_MS)) {
    if (!server) throw new Error('The server stopped before it was ready.');
    if (await canConnect(addr)) return;
    await new Promise((resolve) => setTimeout(resolve, POLL_INTERVAL_MS));
  }
  throw new Error('The server did not start listening in time.');
}

/** The installer stores the chosen data folder as a user variable; read it for a process that predates it. */
function windowsUserIwfHome() {
  if (process.platform !== 'win32') return '';
  try {
    return parseRegIwfHome(
      execFileSync('reg', ['query', 'HKCU\\Environment', '/v', 'IWF_HOME'], { encoding: 'utf8', windowsHide: true }),
    );
  } catch {
    return ''; // not set: the server falls back to ~/.iworkflow
  }
}

function startServer(onListening) {
  const binary = path.join(serverDir(), serverBinaryName(process.platform));
  const child = spawn(binary, serverArgs(), {
    cwd: os.homedir(),
    env: buildServerEnv(process.env, process.platform, windowsUserIwfHome()),
    stdio: ['ignore', 'pipe', 'pipe'],
    windowsHide: true,
  });
  server = child;
  const onLine = (line) => {
    rememberLog(line);
    console.log(`[server] ${line}`);
    accessToken = extractAccessToken(line) ?? accessToken;
    if (isMoveProgress(line)) lastMoveProgress = Date.now();
    const announced = extractListenAddr(line);
    if (announced) onListening(announced);
  };
  readline.createInterface({ input: child.stdout }).on('line', onLine);
  readline.createInterface({ input: child.stderr }).on('line', onLine);
  child.once('error', (error) => rememberLog(String(error)));
  child.once('exit', (code, signal) => {
    server = null;
    if (!quitting && isRestartExit(code)) {
      void restartServer();
    } else if (!quitting) {
      fatal(`The server stopped unexpectedly (${signal ?? `code ${code}`}).`);
    }
  });
}

/**
 * The server exited on purpose (settings changed): start it again. The page reloads itself
 * once the server answers, so the shell only has to trust the new address before that happens.
 */
async function restartServer() {
  try {
    accessToken = null;
    serverAddr = await startAndFindAddr();
    await waitUntilReady(serverAddr);
  } catch (error) {
    fatal(error instanceof Error ? error.message : String(error));
  }
}

function stopServer() {
  const child = server;
  if (!child) return Promise.resolve();
  return new Promise((resolve) => {
    const timer = setTimeout(() => child.kill('SIGKILL'), STOP_GRACE_MS);
    child.once('exit', () => {
      clearTimeout(timer);
      resolve();
    });
    child.kill();
  });
}

function fatal(message) {
  if (quitting) return;
  quitting = true;
  dialog.showErrorBox(APP_TITLE, `${message}\n\n${logTail.join('\n')}`.trim());
  stopServer().finally(() => app.exit(1));
}

function showWindow() {
  if (!mainWindow) return;
  if (mainWindow.isMinimized()) mainWindow.restore();
  mainWindow.show();
  mainWindow.focus();
}

async function createWindow(addr) {
  serverAddr = addr;
  const translucent = transparencyOptions({ platform: process.platform, env: process.env, release: os.release() });
  mainWindow = new BrowserWindow({
    title: APP_TITLE,
    width: 1400,
    height: 900,
    show: false,
    icon: ICON_PATH,
    ...translucent,
    webPreferences: { contextIsolation: true, nodeIntegration: false, sandbox: true },
  });
  mainWindow.once('ready-to-show', () => mainWindow.show());
  // The server stays up for remote devices: closing the window only hides it.
  mainWindow.on('close', (event) => {
    if (!quitting && tray) {
      event.preventDefault();
      mainWindow.hide();
    }
  });
  mainWindow.on('closed', () => {
    mainWindow = null;
  });
  // The page paints an opaque body; replace it so the window material shows through. dom-ready fires before the first
  // paint of each load, and the previous sheet is removed first so loads do not stack copies.
  if (isTranslucent(translucent)) {
    let cssKey = null;
    mainWindow.webContents.on('dom-ready', async () => {
      try {
        if (cssKey) await mainWindow?.webContents.removeInsertedCSS(cssKey).catch(() => {});
        cssKey = (await mainWindow?.webContents.insertCSS(TRANSPARENT_PAGE_CSS)) ?? null;
      } catch (err) {
        rememberLog(`could not make the page translucent: ${err.message}`);
      }
    });
  }
  const keepLocal = (event, url) => {
    if (!isTrustedUrl(url, serverAddr)) {
      event.preventDefault();
      if (/^https?:\/\//.test(url)) shell.openExternal(url);
    }
  };
  mainWindow.webContents.on('will-navigate', keepLocal);
  mainWindow.webContents.setWindowOpenHandler(({ url }) => {
    if (/^https?:\/\//.test(url) && !isTrustedUrl(url, serverAddr)) shell.openExternal(url);
    return { action: 'deny' };
  });
  // First load after startup: the HTTP cache may hold a stale UI, so empty it before navigating.
  // Clearing up front avoids a second navigation that would abort this one (ERR_ABORTED).
  await mainWindow.webContents.session.clearCache();
  return mainWindow.loadURL(windowUrl(addr, accessToken));
}

function createTray(updater) {
  try {
    tray = new Tray(nativeImage.createFromPath(ICON_PATH).resize({ width: TRAY_ICON_SIZE, height: TRAY_ICON_SIZE }));
  } catch {
    tray = null;
    return;
  }
  tray.setToolTip(`${APP_TITLE} (server running)`);
  tray.setContextMenu(
    Menu.buildFromTemplate([
      { label: 'Open iworkflow', click: showWindow },
      ...(updater.enabled
        ? [{ label: 'Check for updates', click: () => void updater.checkNow() }]
        : []),
      { type: 'separator' },
      { label: 'Quit and stop server', click: () => app.quit() },
    ]),
  );
  tray.on('click', showWindow);
}

/** The address is pinned by the environment, or announced by the server once it is bound. */
async function startAndFindAddr() {
  // A pinned address fixes host and port; the scheme still comes from the server's announcement.
  const pinned = process.env.IWORKFLOW_ADDR ? parseSiteAddr(process.env) : null;
  if (pinned && !(await isPortFree(pinned))) {
    throw new Error(
      `Port ${pinned.port} is already in use (another iworkflow instance?). ` +
        'Close it, or set IWORKFLOW_ADDR to another address.',
    );
  }
  return new Promise((resolve, reject) => {
    const startedAt = Date.now();
    const timer = setInterval(() => {
      if (!isStartTimedOut(Date.now(), startedAt, lastMoveProgress, READY_TIMEOUT_MS)) return;
      clearInterval(timer);
      reject(new Error('The server did not announce its address in time.'));
    }, POLL_INTERVAL_MS);
    startServer((announced) => {
      clearInterval(timer);
      resolve(pinned ? { ...pinned, scheme: announced.scheme } : announced);
    });
  });
}

async function main() {
  const addr = await startAndFindAddr();
  await waitUntilReady(addr);
  const updater = startUpdater({
    getWindow: () => mainWindow,
    // The installer cannot replace files while the server binary is running.
    beforeInstall: async () => {
      quitting = true;
      await stopServer();
    },
    recover: () => {
      app.relaunch();
      app.exit(0);
    },
  });
  createTray(updater);
  await createWindow(addr);
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on('second-instance', showWindow);
  // macOS: clicking the Dock icon while the window is hidden brings it back.
  app.on('activate', showWindow);
  // Trust only the local server certificate, never other origins; see trustLocalServerCertificate.
  app.on('certificate-error', (event, _webContents, url, _error, _certificate, callback) =>
    trustLocalServerCertificate(event, url, callback),
  );
  // A plain SIGTERM/SIGINT skips `before-quit`; route it there so the server never outlives us.
  for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => app.quit());
  // Last resort if the process exits some other way.
  process.on('exit', () => {
    if (server) server.kill('SIGKILL');
  });
  app.on('before-quit', (event) => {
    if (quitting && !server) return;
    quitting = true;
    event.preventDefault();
    stopServer().finally(() => app.exit(0));
  });
  // Stay alive with no windows: the server is the product; the tray brings the window back.
  app.on('window-all-closed', () => {
    if (!tray) app.quit();
  });
  app.whenReady().then(() =>
    main().catch((error) => fatal(error instanceof Error ? error.message : String(error))),
  );
}
