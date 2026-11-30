// end2end/jira_mock.cjs
// Mock del Jira Server/Data Center REST v2 para la suite E2E de iworkflow.
// Reproduce EXACTAMENTE el subconjunto que usa ReqwestJiraClientAdapter
// (src/modules/jira/infrastructure/adapters/outbound/api/reqwest_jira_client_adapter.rs):
//   GET  {base}/rest/api/2/myself
//   GET  {base}/rest/api/2/search?jql=&fields=&startAt=&maxResults=
//   GET  {base}/rest/api/2/issue/<KEY>?fields=
//   GET  {base}/rest/api/2/issue/<KEY>/comment?maxResults=
//   POST {base}/rest/api/2/issue/<KEY>/comment           body {"body": str}
//   GET  {base}/rest/api/2/issue/<KEY>/transitions
//   POST {base}/rest/api/2/issue/<KEY>/transitions       body {"transition":{"id":str}}
//   POST {base}/rest/api/2/issue/<KEY>/worklog           body {"started", "timeSpentSeconds", "comment"}
//                                                        -> 201 {"id": "<n>"}
// Control (no Jira):
//   POST /_reset     -> re-siembra issues, limpia comentarios, worklogs añadidos y estados
//   GET  /_health    -> 200 ok
//   POST {base}/rest/api/2/issue/<KEY>/remotelink        body {"globalId", "object": {"url", "title"}}; the same globalId updates the link
//   GET  {base}/rest/api/2/issue/<KEY>/remotelink        -> array of {id, globalId, object: {url, title}}
//   GET  /__remotelinks -> web links añadidos desde el último reset
//   GET  /__worklogs -> worklogs registrados desde el último reset (para leerlos en los tests)
//
// Escucha en 127.0.0.1:<JIRA_MOCK_PORT> (default 9999).
// El cliente envía `Authorization: Bearer <token>` y `Accept: application/json`.
const http = require('node:http');
const url = require('node:url');

const PORT = process.env.JIRA_MOCK_PORT || '9999';

const SEED = [
  {
    key: 'ABC-1',
    fields: {
      summary: 'Falla el login',
      description: 'El login falla en el navegador.',
      status: { name: 'To Do' },
      issuetype: { name: 'Bug' },
      priority: { name: 'High' },
      assignee: { displayName: 'Ana', name: 'ana' },
      reporter: { displayName: 'Luis', name: 'luis' },
      labels: ['backend', 'urgente'],
      updated: '2024-05-01T10:00:00.000+0200',
    },
  },
  {
    key: 'ABC-2',
    fields: {
      summary: 'Mejorar el onboarding',
      description: 'Simplificar el primer uso.',
      status: { name: 'In Progress' },
      issuetype: { name: 'Task' },
      priority: { name: 'Medium' },
      assignee: { displayName: 'Ana', name: 'ana' },
      reporter: { name: 'luis' },
      labels: ['onboarding'],
      updated: '2024-05-02T09:00:00.000+0200',
    },
  },
  {
    key: 'ABC-3',
    fields: {
      summary: 'Documentar la API',
      description: 'Escribir la documentación de la API.',
      status: { name: 'Done' },
      issuetype: { name: 'Task' },
      priority: null,
      assignee: null,
      reporter: { displayName: 'Luis', name: 'luis' },
      labels: [],
      updated: '2024-05-03T12:00:00.000+0200',
    },
  },
];

const TRANSITIONS = [
  { id: '11', name: 'Iniciar', to: { name: 'In Progress' } },
  { id: '31', name: 'Cerrar', to: { name: 'Done' } },
  { id: '10', name: 'Reabrir', to: { name: 'In Progress' } },
];

let state = {};

function seed() {
  state = { issues: {}, comments: {}, worklogs: [], remoteLinks: [], lastWorklogId: 0 };
  for (const i of SEED) {
    state.issues[i.key] = { key: i.key, fields: JSON.parse(JSON.stringify(i.fields)) };
    state.comments[i.key] = [];
  }
}
seed();

// Epic Link custom field of Jira Software, as GET /field reports it.
const EPIC_LINK_FIELD = 'customfield_10014';

function epicIssue(key, summary, status, type, epic, updated) {
  const fields = {
    summary,
    description: '',
    status: { name: status },
    issuetype: { name: type },
    priority: { name: 'Medium' },
    assignee: { displayName: 'Ana', name: 'ana' },
    reporter: { displayName: 'Luis', name: 'luis' },
    labels: [],
    updated,
  };
  if (epic) fields[EPIC_LINK_FIELD] = epic;
  return { key, fields };
}

// Opt-in data (POST /_seed_epics): two epics with children, next to the three default issues.
const EPIC_SEED = [
  epicIssue('EP-10', 'Checkout rediseñado', 'In Progress', 'Epic', null, '2024-06-05T10:00:00.000+0200'),
  epicIssue('CK-1', 'Pasarela de pago', 'Done', 'Story', 'EP-10', '2024-06-04T10:00:00.000+0200'),
  epicIssue('CK-2', 'Validar la tarjeta', 'In Progress', 'Story', 'EP-10', '2024-06-03T10:00:00.000+0200'),
  epicIssue('CK-3', 'Recibo por email', 'To Do', 'Task', 'EP-10', '2024-06-02T10:00:00.000+0200'),
  epicIssue('EP-20', 'Onboarding guiado', 'To Do', 'Epic', null, '2024-06-01T10:00:00.000+0200'),
  epicIssue('ON-1', 'Pantalla de bienvenida', 'To Do', 'Story', 'EP-20', '2024-05-31T10:00:00.000+0200'),
];

function seedEpics() {
  for (const i of EPIC_SEED) {
    state.issues[i.key] = { key: i.key, fields: JSON.parse(JSON.stringify(i.fields)) };
    state.comments[i.key] = [];
  }
}

// Opt-in data (POST /_seed_subtasks): an epic whose task has two subtasks. As in Jira, the subtask
// carries only its parent (a Task), never the Epic Link, so the epic must be inherited from the task.
function subtaskIssue(key, summary, parentKey, parentSummary) {
  const issue = epicIssue(key, summary, 'To Do', 'Sub-task', null, '2024-06-10T10:00:00.000+0200');
  issue.fields.parent = {
    key: parentKey,
    fields: { summary: parentSummary, status: { name: 'In Progress' }, issuetype: { name: 'Task' } },
  };
  return issue;
}

const SUBTASK_SEED = [
  epicIssue('EP-30', 'Facturación', 'In Progress', 'Epic', null, '2024-06-12T10:00:00.000+0200'),
  epicIssue('FA-1', 'Emitir factura', 'In Progress', 'Task', 'EP-30', '2024-06-11T10:00:00.000+0200'),
  subtaskIssue('FA-2', 'Calcular impuestos', 'FA-1', 'Emitir factura'),
  subtaskIssue('FA-3', 'Generar el PDF', 'FA-1', 'Emitir factura'),
];

function seedSubtasks() {
  for (const i of SUBTASK_SEED) {
    state.issues[i.key] = { key: i.key, fields: JSON.parse(JSON.stringify(i.fields)) };
    state.comments[i.key] = [];
  }
}

// Opt-in data (POST /_seed_many_epics): 25 epics, the first with 40 children, so the board scrolls.
function seedManyEpics() {
  for (let e = 1; e <= 25; e++) {
    const key = `BIG-${e}`;
    const day = String(30 - (e % 28)).padStart(2, '0');
    const epic = epicIssue(key, `Epic grande ${e}`, 'In Progress', 'Epic', null, `2024-07-${day}T10:00:00.000+0200`);
    state.issues[key] = { key, fields: epic.fields };
    state.comments[key] = [];
    const kids = e === 1 ? 40 : 2;
    for (let c = 1; c <= kids; c++) {
      const ck = `BG${e}-${c}`;
      const child = epicIssue(ck, `Tarea ${e}.${c}`, 'To Do', 'Task', key, `2024-06-${day}T10:00:00.000+0200`);
      state.issues[ck] = { key: ck, fields: child.fields };
      state.comments[ck] = [];
    }
  }
}

function json(res, value, status = 200) {
  res.writeHead(status, { 'Content-Type': 'application/json', 'Access-Control-Allow-Origin': '*' });
  res.end(JSON.stringify(value, null, 2));
}

function error(res, status, message) {
  json(res, { errorMessages: [message || 'error'], errors: {} }, status);
}

function issueDoc(key) {
  return state.issues[key] ? { ...state.issues[key] } : null;
}

async function readBody(req) {
  return new Promise((resolve) => {
    const chunks = [];
    req.on('data', (d) => chunks.push(d));
    req.on('end', () => resolve(Buffer.concat(chunks).toString()));
  });
}

function parseJson(raw) {
  const t = String(raw || '').trim();
  if (!t) return null;
  try {
    return JSON.parse(t);
  } catch {
    return null;
  }
}

const handlers = {};

handlers['GET myself'] = () => ({ status: 200, body: { id: '10001', displayName: 'E2E User', name: 'e2e' } });

handlers['GET search'] = () => {
  const all = Object.values(state.issues).map((i) => ({ ...i }));
  return { status: 200, body: { startAt: 0, total: all.length, issues: all } };
};

function issueResult(key) {
  const doc = issueDoc(key);
  if (!doc) return { status: 404, body: { errorMessages: ['Issue not found'] } };
  return { status: 200, body: doc };
}

handlers['GET issue'] = (key) => issueResult(key);
handlers['GET comment'] = (key) => {
  if (!issueDoc(key)) return { status: 404, body: { errorMessages: ['Issue not found'] } };
  return { status: 200, body: { comments: state.comments[key].map((c) => ({ ...c })) } };
};
handlers['GET transitions'] = (key) => {
  if (!issueDoc(key)) return { status: 404, body: { errorMessages: ['Issue not found'] } };
  return { status: 200, body: { transitions: TRANSITIONS.map((t) => ({ ...t })) } };
};

async function addComment(req, key) {
  if (!issueDoc(key)) return error(resPlaceholder(), 404, 'Issue not found');
  const raw = await readBody(req);
  const parsed = parseJson(raw) || { body: raw };
  const body = String(parsed.body);
  const id = String(Date.now() + Math.random().toString(36).slice(2));
  const comment = {
    id,
    author: { displayName: 'E2E', name: 'e2e' },
    body,
    created: '2024-05-10T10:00:00.000+0200',
  };
  state.comments[key].push(comment);
  return comment;
}

function resPlaceholder() {
  return { writeHead: () => {}, end: () => {} };
}

async function run(req, res, route, key, action) {
  if (route === 'myself' && req.method === 'GET') {
    const r = handlers['GET myself']();
    json(res, r.body, r.status);
    return;
  }
  if (route === 'field' && req.method === 'GET') {
    json(res, [
      { id: 'summary', name: 'Summary', schema: { type: 'string', system: 'summary' } },
      { id: EPIC_LINK_FIELD, name: 'Epic Link', schema: { type: 'any', custom: 'com.pyxis.greenhopper.jira:gh-epic-link' } },
    ]);
    return;
  }
  if (route === 'search' && req.method === 'GET') {
    const r = handlers['GET search']();
    json(res, r.body, r.status);
    return;
  }
  if (key && route === 'issue') {
    if (action === null) {
      if (req.method === 'GET') {
        const r = handlers['GET issue'](key);
        json(res, r.body, r.status);
        return;
      }
    }
    if (action === 'comment') {
      if (req.method === 'GET') {
        const r = handlers['GET comment'](key);
        json(res, r.body, r.status);
        return;
      }
      if (req.method === 'POST') {
        if (!issueDoc(key)) return error(res, 404, 'Issue not found');
        const raw = await readBody(req);
        const parsed = parseJson(raw) || { body: raw };
        const body = String(parsed.body);
        const id = String(Date.now() + Math.random().toString(36).slice(2));
        state.comments[key].push({
          id,
          author: { displayName: 'E2E', name: 'e2e' },
          body,
          created: '2024-05-10T10:00:00.000+0200',
        });
        return json(res, { id, author: { displayName: 'E2E', name: 'e2e' }, body, created: '2024-05-10T10:00:00.000+0200' });
      }
    }
    if (action === 'remotelink') {
      if (req.method === 'GET') {
        if (!issueDoc(key)) return error(res, 404, 'Issue not found');
        return json(res, state.remoteLinks.filter((l) => l.issueKey === key).map((l, i) => ({
          id: 10000 + i, globalId: l.globalId, object: { url: l.url, title: l.title },
        })));
      }
      if (req.method === 'POST') {
        if (!issueDoc(key)) return error(res, 404, 'Issue not found');
        const parsed = parseJson(await readBody(req));
        const object = parsed && parsed.object;
        if (!parsed || !object || !object.url) return error(res, 400, 'object.url requerido');
        const globalId = parsed.globalId || object.url;
        const link = { issueKey: key, globalId, url: object.url, title: object.title || object.url };
        const at = state.remoteLinks.findIndex((l) => l.issueKey === key && l.globalId === globalId);
        if (at >= 0) state.remoteLinks[at] = link; else state.remoteLinks.push(link);
        return json(res, { id: 10000 + state.remoteLinks.length }, 201);
      }
    }
    if (action === 'worklog') {
      if (req.method === 'POST') {
        if (!issueDoc(key)) return error(res, 404, 'Issue not found');
        const parsed = parseJson(await readBody(req));
        const seconds = parsed ? parsed.timeSpentSeconds : undefined;
        if (!Number.isInteger(seconds) || seconds <= 0) return error(res, 400, 'timeSpentSeconds no válido');
        state.lastWorklogId += 1;
        const id = String(state.lastWorklogId);
        state.worklogs.push({
          id,
          issueKey: key,
          timeSpentSeconds: seconds,
          started: parsed.started ?? null,
          comment: parsed.comment ?? null,
        });
        return json(res, { id }, 201);
      }
    }
    if (action === 'transitions') {
      if (req.method === 'GET') {
        const r = handlers['GET transitions'](key);
        json(res, r.body, r.status);
        return;
      }
      if (req.method === 'POST') {
        const raw = await readBody(req);
        const parsed = parseJson(raw);
        const tid = String(parsed?.transition?.id || '');
        const transition = TRANSITIONS.find((t) => t.id === tid);
        const doc = issueDoc(key);
        if (!doc) return error(res, 404, 'Issue not found');
        if (!transition) return error(res, 400, 'Transition id no válido');
        doc.fields.status = { name: transition.to.name };
        return json(res, {});
      }
    }
  }
  error(res, 404, 'ruta no soportada');
}

const server = http.createServer(async (req, res) => {
  const u = new url.URL(req.url, `http://${req.headers.host || 'localhost'}`);
  const path = u.pathname;
  void u.searchParams;

  if (path === '/_health') return json(res, { ok: true, service: 'jira-mock', issues: Object.keys(state.issues) });
  if (path === '/_seed_epics') {
    seedEpics();
    return json(res, { seeded: true, issues: Object.keys(state.issues) });
  }
  if (path === '/_seed_subtasks') {
    seedSubtasks();
    return json(res, { seeded: true });
  }
  if (path === '/_seed_many_epics') {
    seedManyEpics();
    return json(res, { seeded: true });
  }
  if (path === '/_reset') {
    seed();
    return json(res, { reset: true, issues: Object.keys(state.issues) });
  }
  if (path === '/__remotelinks') return json(res, state.remoteLinks.map((l) => ({ ...l })));
  if (path === '/__worklogs') return json(res, state.worklogs.map((w) => ({ ...w })));

  if (!path.startsWith('/rest/api/2/')) return error(res, 404, 'ruta desconocida');
  const clean = path.replace(/^\/rest\/api\/2\//, '').replace(/^\//, '');
  const parts = clean.split('/').filter(Boolean);
  const route = parts.length ? parts[0] : null;
  let key = null;
  let action = null;
  if (route === 'issue' && parts.length >= 2) {
    key = parts[1];
    if (parts.length >= 3) action = parts[2];
  }

  await run(req, res, route, key, action);
});

server.listen(PORT, '127.0.0.1', () => {
  console.log(`jira-mock escuchando en http://127.0.0.1:${PORT}`);
});
