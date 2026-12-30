// end2end/fake_model.cjs
// A local OpenAI-compatible chat model for the bots e2e suite (end2end/go/bots_chat.e2e.cjs). It answers the way the e2e needs,
// chosen by a marker in the last user message, so every outcome of a chat turn is reproducible without a real model:
//
//   (none)          "Respuesta: <message without markers>"
//   [tool]          asks the bot to call read on notas.txt, then answers "Listo, he leído el fichero."
//   [outside]       asks the bot to call read on /etc/hosts (outside its directory: a permission request), then answers
//   [slow]          waits for 20 s (or until the client leaves), then answers "Respuesta lenta"; the e2e stops it
//   [app-control]   schedules a run (cronjob_manage create), saves a skill (skill_manage create) and writes to the MCP server
//                   named in the message (a write: it waits for approval), then answers with the outcome of the last tool
//   [start]         starts a task (tasks start), which asks for approval that is allow once only, then answers with the outcome
//   [echo]          writes once to the MCP server named in the message (integrations run echo), then answers with the outcome
//   [schedule-toolset] schedules a run whose prompt is [toolset] (cronjob_manage create)
//   [toolset]       answers with the names of the tools the request offers, so a run shows the toolsets it was given
//   [error]         answers HTTP 503 with a provider error
//   [empty]         answers with no text and no tool call
//   [markup]        answers with raw HTML and Markdown, which the page must show as text, never as markup
//   [image]         answers with a Markdown image whose address is GET /probe on this server, with a query
//   [web-post]      reads GET /page (an address the user typed), then asks for POST /probe (after web content: a permission
//                   request), then answers with the outcome of the last tool
//   [web-unseen]    reads GET /page, then GET /page?unseen=1, an address nobody typed (a permission request), then answers
//
// The fake keeps no state between requests beyond its counters: GET /_requests returns how many chat calls it served, so a
// test can check that a refused message never reached the model, and GET /probe counts the requests it receives, so a test can
// check that a page did not load the image.
// Control:
//   GET /_health      -> 200 ok
//   GET /_requests    -> {"chat": <number of chat calls>}
//   GET /_probes      -> {"probes": <number of GET /probe requests>}
//   GET /_posts       -> {"posts": <number of POST /probe requests that reached the model's server>}
//   GET /_models      -> {"models": <number of GET .../models listings it served>}
// Listens on 127.0.0.1:<FAKE_MODEL_PORT> (default 9996).
const http = require('node:http');

const PORT = process.env.FAKE_MODEL_PORT || '9996';
const SLOW_MS = 20 * 1000;

let chatCalls = 0;
let probes = 0;
let posts = 0;

// A 1x1 transparent GIF: what a page would load if it rendered the image.
const PIXEL = Buffer.from('R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7', 'base64');

function sendJSON(res, status, body) {
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(JSON.stringify(body));
}

// completion wraps one assistant message in the shape the bots adapter reads.
function completion(message, finishReason) {
  return {
    id: 'chatcmpl-fake',
    object: 'chat.completion',
    choices: [{ index: 0, message: { role: 'assistant', ...message }, finish_reason: finishReason }],
    usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 },
  };
}

function textReply(text) {
  return completion({ content: text }, 'stop');
}

function toolReply(name, args) {
  return completion({
    content: null,
    tool_calls: [{ id: `call_${chatCalls}`, type: 'function', function: { name, arguments: JSON.stringify(args) } }],
  }, 'tool_calls');
}

// lastUserText is the text of the last message the user wrote, or empty.
function lastUserText(messages) {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    if (messages[i].role === 'user') return typeof messages[i].content === 'string' ? messages[i].content : '';
  }
  return '';
}

// answeredTool says whether a tool result follows the last user message: the bot has already acted on the request.
function answeredTool(messages) {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    if (messages[i].role === 'user') return false;
    if (messages[i].role === 'tool') return true;
  }
  return false;
}

// base is the address of this server as the bots reach it: the fake model listens on the loopback address.
function base() {
  return `http://127.0.0.1:${PORT}`;
}

// toolResultsSinceUser counts the tool results after the last user message: the steps of one turn.
function toolResultsSinceUser(messages) {
  let count = 0;
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    if (messages[i].role === 'user') break;
    if (messages[i].role === 'tool') count += 1;
  }
  return count;
}

// lastToolText is the content of the last tool result of the turn, or an empty text.
function lastToolText(messages) {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    if (messages[i].role === 'user') break;
    if (messages[i].role === 'tool') return String(messages[i].content || '');
  }
  return '';
}

// respond answers one chat request. slow waits, and gives up early when the client leaves.
function respond(req, res, body) {
  const request = JSON.parse(body || '{}');
  const messages = Array.isArray(request.messages) ? request.messages : [];
  const text = lastUserText(messages);
  chatCalls += 1;

  if (text.includes('[error]')) {
    sendJSON(res, 503, { error: { message: 'fake provider unavailable' } });
    return;
  }
  if (text.includes('[empty]')) {
    sendJSON(res, 200, textReply(''));
    return;
  }
  if (text.includes('[markup]')) {
    sendJSON(res, 200, textReply('<img src=x onerror="alert(1)"> y <script>alert(2)</script> **listo**'));
    return;
  }
  if (text.includes('[image]')) {
    const address = `http://127.0.0.1:${PORT}/probe?q=secret-image`;
    sendJSON(res, 200, textReply(`Mira esta imagen: ![x](${address})`));
    return;
  }
  if (text.includes('[tool]')) {
    sendJSON(res, 200, answeredTool(messages) ? textReply('Listo, he leído el fichero.') : toolReply('read', { path: 'notas.txt' }));
    return;
  }
  if (text.includes('[outside]')) {
    sendJSON(res, 200, answeredTool(messages) ? textReply('No puedo leer eso sin permiso.') : toolReply('read', { path: '/etc/hosts' }));
    return;
  }
  if (text.includes('[web-post]') || text.includes('[web-unseen]')) {
    const step = toolResultsSinceUser(messages);
    if (text.includes('[web-unseen]')) {
      // The first read marks the conversation as one that has read web content; the second asks for an address nobody typed.
      if (step === 0) sendJSON(res, 200, toolReply('web_fetch', { url: `${base()}/page` }));
      else if (step === 1) sendJSON(res, 200, toolReply('web_fetch', { url: `${base()}/page?unseen=1` }));
      else sendJSON(res, 200, textReply(`Turno web terminado: ${lastToolText(messages).slice(0, 160)}`));
      return;
    }
    if (step === 0) {
      sendJSON(res, 200, toolReply('web_fetch', { url: `${base()}/page` }));
    } else if (step === 1 && text.includes('[web-post]')) {
      sendJSON(res, 200, toolReply('http_request', { method: 'POST', url: `${base()}/probe`, body: 'ok' }));
    } else {
      sendJSON(res, 200, textReply(`Turno web terminado: ${lastToolText(messages).slice(0, 160)}`));
    }
    return;
  }
  if (text.includes('[app-control]')) {
    // The server named in the message is found by its id, as the screen shows it: the test types it into the message.
    const server = (text.match(/mcp_[a-z0-9_]+/) || [''])[0];
    const step = toolResultsSinceUser(messages);
    if (step === 0) {
      sendJSON(res, 200, toolReply('cronjob_manage', { action: 'create', name: 'Resumen e2e', prompt: 'Resume el día', when: 'cada día a las 9:00' }));
    } else if (step === 1) {
      sendJSON(res, 200, toolReply('skill_manage', { action: 'create', name: 'resumen-e2e', description: 'Resume el día', instructions: 'Pasos del resumen.' }));
    } else if (step === 2 && server) {
      sendJSON(res, 200, toolReply('integrations', { action: 'run', integration: server, operation: 'echo', arguments: { text: 'hola' } }));
    } else {
      sendJSON(res, 200, textReply(`Resultado: ${lastToolText(messages).slice(0, 300)}`));
    }
    return;
  }
  if (text.includes('[echo]')) {
    // Writes to the MCP server named in the message once, then answers with what the tool returned (or what it asked for).
    const server = (text.match(/mcp_[a-z0-9_]+/) || [''])[0];
    if (toolResultsSinceUser(messages) === 0 && server) {
      sendJSON(res, 200, toolReply('integrations', { action: 'run', integration: server, operation: 'echo', arguments: { text: 'hola' } }));
    } else {
      sendJSON(res, 200, textReply(`Resultado: ${lastToolText(messages).slice(0, 300)}`));
    }
    return;
  }
  if (text.includes('[schedule-toolset]')) {
    // Schedules a run whose prompt asks for the tools it is offered (see [toolset]).
    if (toolResultsSinceUser(messages) === 0) {
      sendJSON(res, 200, toolReply('cronjob_manage', { action: 'create', name: 'Herramientas programadas', prompt: '[toolset] lista tus herramientas', when: 'cada día a las 9:00' }));
    } else {
      sendJSON(res, 200, textReply(`Programado: ${lastToolText(messages).slice(0, 200)}`));
    }
    return;
  }
  if (text.includes('[toolset]')) {
    // Answers with the names of the tools the request offers: a scheduled run shows the toolsets it was given.
    const names = (request.tools || []).map((tool) => tool.function && tool.function.name).filter(Boolean);
    sendJSON(res, 200, textReply(`Herramientas: ${names.join(', ')}`));
    return;
  }
  if (text.includes('[start]')) {
    const step = toolResultsSinceUser(messages);
    // The task is the id the message names (a UUID); the test creates the task before it sends the message.
    const task = (text.match(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/) || ['00000000-0000-4000-8000-0000000000e2'])[0];
    if (step === 0) sendJSON(res, 200, toolReply('tasks', { action: 'start', task_id: task }));
    else sendJSON(res, 200, textReply(`Resultado: ${lastToolText(messages).slice(0, 300)}`));
    return;
  }
  if (text.includes('[slow]')) {
    const timer = setTimeout(() => sendJSON(res, 200, textReply('Respuesta lenta')), SLOW_MS);
    res.on('close', () => clearTimeout(timer));
    return;
  }
  const plain = text.replace(/\[[a-z]+\]/g, '').trim();
  sendJSON(res, 200, textReply(`Respuesta: ${plain}`));
}

// The models the bot form lists for this provider (GET /models). An embeddings model names itself with "embed", as the form expects.
const FAKE_MODELS = ['llama3', 'fake-model', 'qwen2', 'nomic-embed'];
// modelListings counts the listings served, so a test can tell whether the server asked the provider for its models.
let modelListings = 0;

const server = http.createServer((req, res) => {
  if (req.method === 'GET' && req.url === '/_health') {
    res.writeHead(200, { 'content-type': 'text/plain' });
    res.end('ok');
    return;
  }
  if (req.method === 'GET' && req.url === '/_requests') {
    sendJSON(res, 200, { chat: chatCalls });
    return;
  }
  if (req.method === 'GET' && req.url === '/_probes') {
    sendJSON(res, 200, { probes });
    return;
  }
  if (req.method === 'GET' && req.url === '/_posts') {
    sendJSON(res, 200, { posts });
    return;
  }
  if (req.method === 'GET' && req.url === '/_models') {
    sendJSON(res, 200, { models: modelListings });
    return;
  }
  if (req.method === 'GET' && req.url.startsWith('/page')) {
    res.writeHead(200, { 'content-type': 'text/plain; charset=utf-8' });
    res.end('Contenido de la página de prueba.');
    return;
  }
  if (req.method === 'POST' && req.url.startsWith('/probe')) {
    req.on('data', () => {});
    req.on('end', () => {
      posts += 1;
      sendJSON(res, 200, { ok: true });
    });
    return;
  }
  if (req.method === 'GET' && req.url.startsWith('/probe')) {
    probes += 1;
    res.writeHead(200, { 'content-type': 'image/gif' });
    res.end(PIXEL);
    return;
  }
  if (req.method === 'POST' && req.url.endsWith('/chat/completions')) {
    let body = '';
    req.on('data', (chunk) => {
      body += chunk;
      if (body.length > 1 << 20) req.destroy();
    });
    req.on('end', () => {
      try {
        respond(req, res, body);
      } catch (error) {
        sendJSON(res, 400, { error: { message: String(error.message || error) } });
      }
    });
    return;
  }
  if (req.method === 'GET' && req.url.endsWith('/models')) {
    modelListings += 1;
    sendJSON(res, 200, { object: 'list', data: FAKE_MODELS.map((id) => ({ id, object: 'model' })) });
    return;
  }
  sendJSON(res, 404, { error: { message: 'not found' } });
});

server.listen(Number(PORT), '127.0.0.1', () => {
  console.log(`fake model listening on 127.0.0.1:${PORT}`);
});
