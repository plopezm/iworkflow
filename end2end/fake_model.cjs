// end2end/fake_model.cjs
// A local OpenAI-compatible chat model for the bots e2e suite (end2end/go/bots_chat.e2e.cjs). It answers the way the e2e needs,
// chosen by a marker in the last user message, so every outcome of a chat turn is reproducible without a real model:
//
//   (none)          "Respuesta: <message without markers>"
//   [tool]          asks the bot to call read on notas.txt, then answers "Listo, he leído el fichero."
//   [outside]       asks the bot to call read on /etc/hosts (outside its directory: a permission request), then answers
//   [slow]          waits for 20 s (or until the client leaves), then answers "Respuesta lenta"; the e2e stops it
//   [error]         answers HTTP 503 with a provider error
//   [empty]         answers with no text and no tool call
//   [markup]        answers with raw HTML and Markdown, which the page must show as text, never as markup
//   [image]         answers with a Markdown image whose address is GET /probe on this server, with a query
//
// The fake keeps no state between requests beyond its counters: GET /_requests returns how many chat calls it served, so a
// test can check that a refused message never reached the model, and GET /probe counts the requests it receives, so a test can
// check that a page did not load the image.
// Control:
//   GET /_health      -> 200 ok
//   GET /_requests    -> {"chat": <number of chat calls>}
//   GET /_probes      -> {"probes": <number of GET /probe requests>}
// Listens on 127.0.0.1:<FAKE_MODEL_PORT> (default 9996).
const http = require('node:http');

const PORT = process.env.FAKE_MODEL_PORT || '9996';
const SLOW_MS = 20 * 1000;

let chatCalls = 0;
let probes = 0;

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
  if (text.includes('[slow]')) {
    const timer = setTimeout(() => sendJSON(res, 200, textReply('Respuesta lenta')), SLOW_MS);
    res.on('close', () => clearTimeout(timer));
    return;
  }
  const plain = text.replace(/\[[a-z]+\]/g, '').trim();
  sendJSON(res, 200, textReply(`Respuesta: ${plain}`));
}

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
  sendJSON(res, 404, { error: { message: 'not found' } });
});

server.listen(Number(PORT), '127.0.0.1', () => {
  console.log(`fake model listening on 127.0.0.1:${PORT}`);
});
