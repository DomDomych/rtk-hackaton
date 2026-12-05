import { createReadStream } from 'node:fs';
import { randomUUID } from 'node:crypto';
import { stat } from 'node:fs/promises';
import { createServer, request } from 'node:http';
import { extname, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const staticRoot = resolve(fileURLToPath(new URL('./dist', import.meta.url)));
const gateway = new URL(process.env.GATEWAY_URL ?? 'http://api-gateway:8080');
const port = Number(process.env.PORT ?? 3000);
const mime = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.ico': 'image/x-icon',
};

if (gateway.protocol !== 'http:') {
  throw new Error('GATEWAY_URL must use internal HTTP');
}

function proxy(req, res) {
  const incomingID = req.headers['x-request-id'];
  const requestId = typeof incomingID === 'string' && /^[a-zA-Z0-9._:-]{1,128}$/.test(incomingID)
    ? incomingID : randomUUID();
  req.headers['x-request-id'] = requestId;
  const headers = { ...req.headers, host: gateway.host, 'x-request-id': requestId };
  delete headers.connection;
  delete headers.upgrade;

  const upstream = request({
    hostname: gateway.hostname,
    port: gateway.port || 80,
    method: req.method,
    path: req.url,
    headers,
  }, (response) => {
    res.writeHead(response.statusCode ?? 503, response.headers);
    response.on('error', () => res.destroy());
    response.pipe(res);
  });

  upstream.setTimeout(20_000, () => upstream.destroy(new Error('Gateway timeout')));
  upstream.on('error', (error) => {
    console.error(JSON.stringify({ service: 'frontend', event: 'gateway_proxy_error', requestId, method: req.method, upstream: routeGroup((req.url ?? '').split('?')[0]), errorType: error.code || 'UPSTREAM_ERROR' }));
    if (res.headersSent) {
      res.destroy();
      return;
    }
    res.writeHead(503, { 'content-type': 'application/json', 'x-request-id': requestId });
    res.end(JSON.stringify({ error: {
      code: 'GATEWAY_UNAVAILABLE',
      message: 'Шлюз API недоступен',
      requestId,
    } }));
  });
  res.on('close', () => {
    if (!res.writableEnded) upstream.destroy();
  });
  req.on('error', () => upstream.destroy());
  req.pipe(upstream);
}

async function serveFile(req, res, pathname) {
  if (req.method !== 'GET' && req.method !== 'HEAD') {
    res.writeHead(405, { allow: 'GET, HEAD' }).end();
    return;
  }

  const file = resolve(staticRoot, '.' + pathname);
  if (file !== staticRoot && !file.startsWith(staticRoot + sep)) {
    res.writeHead(404).end();
    return;
  }

  let selected = pathname === '/api-docs' || pathname === '/api-docs/'
    ? resolve(staticRoot, 'api-docs/index.html') : file;
  let info = await stat(selected).catch(() => null);
  if (!info?.isFile() && !extname(pathname)) {
    selected = resolve(staticRoot, 'index.html');
    info = await stat(selected).catch(() => null);
  }
  if (!info?.isFile()) {
    res.writeHead(404).end();
    return;
  }

  res.writeHead(200, {
    'content-type': mime[extname(selected)] ?? 'application/octet-stream',
    'content-length': info.size,
    'x-content-type-options': 'nosniff',
  });
  if (req.method === 'HEAD') {
    res.end();
    return;
  }
  const stream = createReadStream(selected);
  stream.on('error', () => res.destroy());
  res.on('close', () => stream.destroy());
  stream.pipe(res);
}

function routeGroup(pathname) {
  if (pathname.startsWith('/api/')) return pathname.split('/')[2] || 'api';
  if (pathname.startsWith('/api-docs')) return 'api-docs';
  return 'static';
}

createServer((req, res) => {
  if (typeof req.headers['x-request-id'] !== 'string' || !/^[a-zA-Z0-9._:-]{1,128}$/.test(req.headers['x-request-id'])) {
    req.headers['x-request-id'] = randomUUID();
  }
  const started = process.hrtime.bigint();
  res.on('finish', () => {
    const route = routeGroup((req.url ?? '').split('?')[0]);
    console.info(JSON.stringify({ service: 'frontend', event: 'http_request', requestId: req.headers['x-request-id'] || '', method: req.method, route, status: res.statusCode, durationMs: Number((process.hrtime.bigint() - started) / 1000000n) }));
  });
  if (req.url.startsWith('/api/')) {
    proxy(req, res);
    return;
  }

  let pathname;
  try {
    pathname = decodeURIComponent(new URL(req.url, 'http://frontend').pathname);
  } catch {
    res.writeHead(400).end();
    return;
  }
  serveFile(req, res, pathname).catch(() => {
    if (res.headersSent) res.destroy();
    else res.writeHead(500).end();
  });
}).listen(port, '0.0.0.0');
