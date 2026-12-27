import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { extname } from 'node:path';
import { randomUUID } from 'node:crypto';
import { check, Problem } from './db.js';
import { cookie, sessionToken, signIn, signOut, identity } from './auth.js';
import { state, book, act, presence } from './dispatch.js';

const mime = {
  '.txt': 'text/plain',
  '.js': 'text/javascript',
  '.html': 'text/html',
  '.svg': 'image/svg+xml',
  '.css': 'text/css',
  '.woff2': 'font/woff2',
};
const authPaths = ['/api/login', '/api/register', '/api/demo'];
const changes = { '/api/book': book, '/api/ride': act, '/api/availability': presence };
function send(res, status, data) {
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8',
    'Cache-Control': 'no-store',
  });
  res.end(JSON.stringify(data));
}
async function body(req) {
  check(req.headers['content-type']?.split(';')[0] === 'application/json', 415, 'Send a JSON body.');
  check(
    !req.headers['sec-fetch-site'] || ['same-origin', 'none'].includes(req.headers['sec-fetch-site']),
    403,
    'Use the original site.',
  );
  if (req.headers.origin) {
    check(
      req.headers.origin === 'https://' + req.headers.host ||
        req.headers.origin === 'http://' + req.headers.host,
      403,
      'Invalid origin.',
    );
  }
  let size = 0;
  const parts = [];
  for await (const chunk of req) {
    size += chunk.length;
    check(size <= 8192, 413, 'Request is too large.');
    parts.push(chunk);
  }
  let data;
  try {
    data = JSON.parse(Buffer.concat(parts).toString());
  } catch {
    throw new Problem(400, 'Malformed request.');
  }
  check(
    data &&
      typeof data === 'object' &&
      !Array.isArray(data) &&
      !JSON.stringify(data).includes('\\u0000'),
  );
  return data;
}

function limiter() {
  const counts = new Map();
  return (key, limit) => {
    const now = Date.now();
    if (counts.size >= 5000) {
      for (const [k, v] of counts) if (v.until < now) counts.delete(k);
      check(counts.size < 5000 || counts.has(key), 429, 'Server is busy. Try again shortly.');
    }
    if (!counts.has(key) || counts.get(key).until < now)
      counts.set(key, { until: now + 60000, hits: 0 });
    check(++counts.get(key).hits <= limit, 429, 'Too many requests. Try again in a minute.');
  };
}

export function makeServer(db, { secure = false, assets = 'dist' } = {}) {
  const limit = limiter();
  const server = createServer(async (req, res) => {
    const requestId = randomUUID();
    res.setHeader('X-Request-ID', requestId);
    res.setHeader('X-Content-Type-Options', 'nosniff');
    res.setHeader('Referrer-Policy', 'no-referrer');
    res.setHeader('Permissions-Policy', 'geolocation=(self), microphone=(), camera=()');
    res.setHeader(
      'Content-Security-Policy',
      "default-src 'self'; img-src 'self' data:; style-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'",
    );
    try {
      const path = req.url.split('?')[0];
      const token = sessionToken(req);
      if (req.method === 'GET' || req.method === 'HEAD') {
        if (path === '/healthz' || path === '/readyz') {
          if (path === '/readyz') await db.query('SELECT 1 FROM web_sessions LIMIT 1');
          return send(res, 200, { ok: true });
        }
        if (path === '/api/state') return send(res, 200, await state(db, await identity(db, token)));
        const file = path === '/' ? 'index.html' : path.slice(1);
        const type = mime[extname(file)];
        check(type && /^[a-z0-9-]+\.[a-z0-9]+$/i.test(file), 404, 'Page not found.');
        const content = await readFile(new URL('../' + assets + '/' + file, import.meta.url));
        res.writeHead(200, { 'Content-Type': type, 'Cache-Control': 'no-cache' });
        return res.end(content);
      }
      check(req.method === 'POST', 405, 'Method not allowed.');
      const data = await body(req);
      if (authPaths.includes(path)) {
        const ip = process.env.RENDER
          ? req.headers['x-forwarded-for']?.split(',').at(-1).trim()
          : req.socket.remoteAddress;
        limit('auth:' + ip, 20);
        const replacement = await db.transaction((tx) => signIn(tx, path.slice(5), data, token));
        res.setHeader('Set-Cookie', cookie(replacement, secure));
        return send(res, 200, { ok: true });
      }
      if (path === '/api/logout') {
        await db.transaction((tx) => signOut(tx, token));
        res.setHeader('Set-Cookie', cookie('', secure));
        return send(res, 200, { ok: true });
      }
      check(Object.hasOwn(changes, path), 404, 'Unknown endpoint.');
      const user = await identity(db, token);
      check(user, 401, 'Sign in again to continue.');
      limit(user.id, 60);
      const result = await db.transaction((tx) => changes[path](tx, user, data));
      send(res, 200, result ?? { ok: true });
    } catch (err) {
      if (err instanceof Problem) return send(res, err.status, { error: err.message });
      if (err.code === 'ENOENT') return send(res, 404, { error: 'Page not found.' });
      if (['23505', 'P0001', '40001', '40P01'].includes(err.code))
        return send(res, 409, { error: 'Ride already taken or active. Check your current ride.' });
      console.error(JSON.stringify({ requestId, error: err.code ?? err.name }));
      send(res, 503, { error: 'Service temporarily unavailable. Please retry.', requestId });
    }
  });
  server.headersTimeout = 10000;
  server.requestTimeout = 15000;
  return server;
}
