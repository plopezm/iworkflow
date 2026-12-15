// end2end/gitlab_mock.cjs
// Mock mínimo de la API REST v4 de GitLab para la suite E2E (módulo code_hosting).
// Cubre exactamente lo que usa GitLabHttpClientAdapter:
//   GET  /api/v4/user                                         (token válido: GITLAB_MOCK_TOKEN)
//   GET  /api/v4/projects/:p/repository/branches/:b           (siempre 200: la rama "está publicada")
//   GET  /api/v4/projects/:p/merge_requests?source_branch=    (lista, más reciente primero)
//   POST /api/v4/projects/:p/merge_requests                   (crea un MR abierto)
//   GET  /api/v4/projects/:p/merge_requests/:iid
//   GET  /api/v4/projects/:p/merge_requests/:iid/pipelines    (vacío; ver marcadores del título)
//   GET  /api/v4/projects/:p/pipelines/:id/jobs               (jobs del pipeline del marcador)
// Marcadores en el título del MR (los pone el e2e al crearlo) para ver cada fase del panel:
//   [ci:ok] pipeline correcto, [ci:failed] pipeline con un job fallido, [ci:running] pipeline en curso,
//   [conflict] el MR tiene conflictos. Sin marcador: sin pipeline y mezclable.
//   [checking] the merge check never finishes (detailed_merge_status "checking" on every read).
//   [checking-then-conflict] "checking" for the first CHECKS_BEFORE_CONFLICT reads, then "conflict". Counting rule: only
//   the single-request read (GET .../merge_requests/:iid, the recheck the panel makes for an open request) advances the
//   counter. The list by branch (GET .../merge_requests?source_branch=) answers the current state without counting, and so
//   does a write. So each panel render moves the counter by exactly one, whatever else the panel reads, and the panel
//   reloads itself until the conflict shows, on a poll the e2e can predict.
//   PUT  /api/v4/projects/:p/merge_requests/:iid/merge        (pasa a "merged")
// The merge requests belong to the project of the path (:p, URL-encoded, e.g. acme%2Fapi): two projects with a branch of
// the same name, as the projects of a multi-project task, do not see each other's requests. The IIDs keep one counter.
// Control: GET /_health, GET /_reset.
const http = require('node:http');

const PORT = process.env.GITLAB_MOCK_PORT || '9998';
const TOKEN = process.env.GITLAB_MOCK_TOKEN || 'gl-good-token';
// Reads of a [checking-then-conflict] request that still answer "checking" before it reports the conflict.
const CHECKS_BEFORE_CONFLICT = 4;

let mrs = [];
let nextIid = 1;

// The JSON of a merge request as a read answers it. Only a single-request read (`counts` true) of a
// [checking-then-conflict] request advances its counter; the merge status depends on how many of those it has seen.
function readView(mr, counts) {
  const title = mr.title || '';
  if (/\[checking-then-conflict\]/.test(title)) {
    if (counts) mr.reads = (mr.reads || 0) + 1;
    const conflict = (mr.reads || 0) > CHECKS_BEFORE_CONFLICT;
    return { ...mr, detailed_merge_status: conflict ? 'conflict' : 'checking', has_conflicts: conflict };
  }
  if (/\[checking\]/.test(title)) return { ...mr, detailed_merge_status: 'checking', has_conflicts: false };
  return mr;
}

// The project path of a /projects/:p/... request, decoded ("acme%2Fapi" -> "acme/api").
function projectOf(pathname) {
  const m = pathname.match(/\/projects\/([^/]+)/);
  return m ? decodeURIComponent(m[1]) : '';
}

function send(res, status, body) {
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(JSON.stringify(body));
}

const server = http.createServer((req, res) => {
  const url = new URL(req.url, `http://127.0.0.1:${PORT}`);
  const p = url.pathname;
  if (p === '/_health') return send(res, 200, { ok: true });
  if (p === '/_reset') { mrs = []; nextIid = 1; return send(res, 200, { ok: true }); }
  const project = projectOf(p);
  if (req.headers['private-token'] !== TOKEN) return send(res, 401, { message: '401 Unauthorized' });

  let body = '';
  req.on('data', (c) => (body += c));
  req.on('end', () => {
    if (p === '/api/v4/user') return send(res, 200, { username: 'e2e-user' });
    if (/\/repository\/branches\//.test(p)) return send(res, 200, { name: 'branch' });
    let m = p.match(/\/projects\/[^/]+\/merge_requests$/);
    if (m && req.method === 'GET') {
      const src = url.searchParams.get('source_branch');
      return send(res, 200, mrs.filter((x) => x.project === project && (!src || x.source_branch === src)).reverse().map((x) => readView(x, false)));
    }
    if (m && req.method === 'POST') {
      const input = JSON.parse(body || '{}');
      const mr = {
        iid: nextIid++,
        project,
        title: input.title,
        state: 'opened',
        source_branch: input.source_branch,
        target_branch: input.target_branch,
        web_url: `http://127.0.0.1:${PORT}/mr/${nextIid - 1}`,
        detailed_merge_status: /\[conflict\]/.test(input.title || '') ? 'conflict' : 'mergeable',
        has_conflicts: /\[conflict\]/.test(input.title || ''),
      };
      mrs.push(mr);
      return send(res, 201, mr);
    }
    m = p.match(/\/merge_requests\/(\d+)\/pipelines$/);
    if (m) {
      const mr = mrs.find((x) => x.project === project && x.iid === Number(m[1]));
      const kind = ((mr && mr.title) || '').match(/\[ci:(ok|failed|running)\]/);
      if (!kind) return send(res, 200, []);
      const status = { ok: 'success', failed: 'failed', running: 'running' }[kind[1]];
      return send(res, 200, [{ id: 1000 + Number(m[1]), status, web_url: `http://127.0.0.1:${PORT}/pipelines/${1000 + Number(m[1])}` }]);
    }
    m = p.match(/\/pipelines\/(\d+)\/jobs$/);
    if (m) {
      const iid = Number(m[1]) - 1000;
      const mr = mrs.find((x) => x.project === project && x.iid === iid);
      const kind = ((mr && mr.title) || '').match(/\[ci:(ok|failed|running)\]/);
      const mk = (id, name, stage, status) => ({ id, name, stage, status, web_url: `http://127.0.0.1:${PORT}/jobs/${id}` });
      const state = { ok: ['success', 'success', 'success'], failed: ['success', 'failed', 'skipped'], running: ['success', 'running', 'pending'] }[kind ? kind[1] : 'ok'];
      return send(res, 200, [mk(1, 'build', 'build', state[0]), mk(2, 'test', 'test', state[1]), mk(3, 'deploy', 'deploy', state[2])]);
    }
    m = p.match(/\/merge_requests\/(\d+)\/merge$/);
    if (m && req.method === 'PUT') {
      const mr = mrs.find((x) => x.project === project && x.iid === Number(m[1]));
      if (!mr) return send(res, 404, { message: '404 Not found' });
      mr.state = 'merged';
      return send(res, 200, mr);
    }
    m = p.match(/\/merge_requests\/(\d+)$/);
    if (m) {
      const mr = mrs.find((x) => x.project === project && x.iid === Number(m[1]));
      return mr ? send(res, 200, readView(mr, true)) : send(res, 404, { message: '404 Not found' });
    }
    return send(res, 404, { message: `no mock for ${req.method} ${p}` });
  });
});

server.listen(Number(PORT), '127.0.0.1', () => console.log(`gitlab-mock escuchando en http://127.0.0.1:${PORT}`));
