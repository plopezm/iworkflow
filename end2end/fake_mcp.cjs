// end2end/fake_mcp.cjs
// A minimal MCP server for the bots e2e suites (the MCP servers tab and the chat that calls their tools). It offers two tools:
// `lookup` and `echo`. Both answer with the arguments they received, so a test can see what ran.
//
//   node end2end/fake_mcp.cjs --stdio     speaks JSON-RPC lines on stdin and stdout (a local MCP server)
//   FAKE_MCP_PORT=<port> node end2end/fake_mcp.cjs
//                                         serves the MCP streamable HTTP transport on 127.0.0.1:<port> (a remote one), with
//                                         JSON answers only (no event streams)
//
// The HTTP server also keeps a count of the tool calls it served, for a test to check that a refused call never ran:
//   GET /_health   -> 200 ok
//   GET /_calls    -> {"calls": <number of tools/call requests served>}
const readline = require('node:readline');
const http = require('node:http');

const TOOLS = [
  {
    name: 'lookup',
    description: 'Busca un dato por su clave.',
    inputSchema: { type: 'object', properties: { q: { type: 'string', description: 'La clave que se busca.' } }, required: ['q'] },
  },
  {
    name: 'echo',
    description: 'Escribe el texto en el servidor.',
    inputSchema: { type: 'object', properties: { text: { type: 'string', description: 'El texto que se escribe.' } } },
  },
];

const SUPPORTED = ['2025-06-18', '2025-03-26', '2024-11-05'];
let calls = 0;

// handle answers one JSON-RPC message. A notification (no id) has no answer.
function handle(message) {
  if (message.id === undefined) return null;
  const base = { jsonrpc: '2.0', id: message.id };
  switch (message.method) {
    case 'initialize': {
      const requested = message.params && message.params.protocolVersion;
      const version = SUPPORTED.includes(requested) ? requested : SUPPORTED[0];
      return { ...base, result: { protocolVersion: version, capabilities: { tools: {} }, serverInfo: { name: 'iwf-fake-mcp', version: '1.0.0' } } };
    }
    case 'ping':
      return { ...base, result: {} };
    case 'tools/list':
      return { ...base, result: { tools: TOOLS } };
    case 'tools/call': {
      calls += 1;
      const name = message.params && message.params.name;
      const args = (message.params && message.params.arguments) || {};
      if (!TOOLS.some((tool) => tool.name === name)) {
        return { ...base, error: { code: -32602, message: `unknown tool ${name}` } };
      }
      return { ...base, result: { content: [{ type: 'text', text: `${name} ${JSON.stringify(args)}` }], isError: false } };
    }
    default:
      return { ...base, error: { code: -32601, message: `method not found: ${message.method}` } };
  }
}

function serveStdio() {
  const lines = readline.createInterface({ input: process.stdin });
  lines.on('line', (line) => {
    if (!line.trim()) return;
    const answer = handle(JSON.parse(line));
    if (answer) process.stdout.write(`${JSON.stringify(answer)}\n`);
  });
}

function serveHTTP(port) {
  const server = http.createServer((req, res) => {
    if (req.method === 'GET' && req.url === '/_health') {
      res.writeHead(200, { 'content-type': 'text/plain' });
      res.end('ok');
      return;
    }
    if (req.method === 'GET' && req.url === '/_calls') {
      res.writeHead(200, { 'content-type': 'application/json' });
      res.end(JSON.stringify({ calls }));
      return;
    }
    if (req.url !== '/mcp') {
      res.writeHead(404, { 'content-type': 'text/plain' });
      res.end('not found');
      return;
    }
    if (req.method !== 'POST') {
      // No server-to-client stream: a GET is answered as the spec allows.
      res.writeHead(405, { allow: 'POST' });
      res.end();
      return;
    }
    let body = '';
    req.on('data', (chunk) => {
      body += chunk;
      if (body.length > 1 << 20) req.destroy();
    });
    req.on('end', () => {
      let message;
      try {
        message = JSON.parse(body);
      } catch (error) {
        res.writeHead(400, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ jsonrpc: '2.0', id: null, error: { code: -32700, message: 'parse error' } }));
        return;
      }
      const answer = handle(message);
      if (!answer) {
        res.writeHead(202);
        res.end();
        return;
      }
      res.writeHead(200, { 'content-type': 'application/json' });
      res.end(JSON.stringify(answer));
    });
  });
  server.listen(port, '127.0.0.1', () => {
    console.log(`fake MCP listening on 127.0.0.1:${port}`);
  });
}

if (process.argv.includes('--stdio')) {
  serveStdio();
} else {
  serveHTTP(Number(process.env.FAKE_MCP_PORT || '9995'));
}
