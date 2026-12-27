import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { parse } from 'yaml';
import { openDatabase, migrate } from '../app/db.js';
import { cleanSessions } from '../app/auth.js';
import { makeServer } from '../app/http.js';
import { estimate, stops, route } from '../web/city.js';

let db, server, base;
before(async () => {
  db = await openDatabase(process.env.TEST_DATABASE_URL, 'memory://');
  await migrate(db);
  await migrate(db);
  server = makeServer(db);
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  base = 'http://127.0.0.1:' + server.address().port;
});
after(async () => {
  server?.close();
  await db?.close();
});

function client() {
  let cookie = '';
  async function call(path, data, expected = 200) {
    const r = await fetch(base + '/api/' + path, {
      headers: { cookie, 'content-type': 'application/json' },
      method: data ? 'POST' : 'GET',
      body: JSON.stringify(data),
    });
    const result = await r.json();
    assert.equal(r.status, expected, path + ' ' + JSON.stringify(result));
    if (r.headers.has('set-cookie')) {
      assert.match(r.headers.get('set-cookie'), /HttpOnly; SameSite=Lax/);
      cookie = r.headers.get('set-cookie').split(';')[0];
    }
    return result;
  }
  return {
    call,
    state: () => call('state'),
    ride: (id, action, expected = 200) => call('ride', { id, action }, expected),
  };
}

function credentials(role, vehicle = 'standard') {
  return {
    name: 'Test ' + role,
    email: randomUUID() + '@example.com',
    password: 'test-pass-42',
    role,
    vehicle,
  };
}
async function account(role, vehicle) {
  const c = client();
  await c.call('register', credentials(role, vehicle));
  return c;
}
const booking = (vehicle = 'standard') => ({ from: 'plaza', to: 'mall', vehicle, key: randomUUID() });
const online = (c, stop = 'plaza') => c.call('availability', { online: true, stop });
test('Render uses private database URL and valid readiness endpoint', async () => {
  const yaml = parse(await readFile('render.yaml', 'utf8'));
  const service = yaml.services[0];
  assert.equal(
    service.envVars.find((v) => v.key === 'DATABASE_URL').fromDatabase.name,
    yaml.databases[0].name,
  );
  assert.deepEqual(yaml.databases[0].ipAllowList, []);
  for (const path of ['/healthz', service.healthCheckPath])
    assert.equal((await fetch(base + path)).status, 200);
  assert.equal((await db.query('SELECT count(*)::int n FROM dispatch_migrations')).rows[0].n, 8);
});
test('estimates and map geometry agree for every supported stop pair', () => {
  for (const a of Object.keys(stops))
    for (const b of Object.keys(stops)) {
      if (a === b) {
        assert.equal(estimate(a, b, 'auto'), null);
        continue;
      }
      assert.ok(estimate(a, b, 'auto').fare < estimate(a, b, 'standard').fare);
      const path = route(a, b);
      assert.deepEqual(path[0], [stops[a].x, stops[a].y]);
      assert.deepEqual(path.at(-1), [stops[b].x, stops[b].y]);
      path.slice(1).forEach(([x, y], i) => assert.ok(x === path[i][0] || y === path[i][1]));
    }
});
test('credentials, revocation, cross-origin, malformed and unauthorized requests', async () => {
  const c = client(),
    info = credentials('rider');
  await c.call('book', booking(), 401);
  await c.call('register', info);
  await c.call('register', info, 409);
  await c.call('availability', { online: true, stop: 'mall' }, 403);
  await c.call('logout', {});
  assert.equal((await c.state()).user, null);
  await c.call('login', { ...info, password: 'not-correct' }, 401);
  await c.call('login', info);
  assert.equal((await c.state()).user.name, info.name);
  for (const [body, status, origin] of [
    ['{', 400, base],
    ['{}', 403, 'https://untrusted.example'],
    ['x'.repeat(9000), 413, base],
  ]) {
    assert.equal(
      (
        await fetch(base + '/api/login', {
          method: 'POST',
          headers: { origin, 'content-type': 'application/json' },
          body,
        })
      ).status,
      status,
    );
  }
  assert.equal((await fetch(base + '/app/auth.js')).status, 404);
});
test('live booking is idempotent, restricted to parties, and receipts retain the quote', async () => {
  const r = await account('rider'),
    d = await account('driver'),
    other = await account('rider');
  await online(d);
  const order = booking();
  await r.call('book', { ...order, from: 'unknown' }, 400);
  const { id } = await r.call('book', { ...order, fare: 1 });
  assert.equal((await r.call('book', order)).id, id);
  await r.call('book', { ...order, to: 'lake' }, 409);
  await r.call('book', booking(), 409);
  assert.equal((await d.state()).offers[0].id, id);
  await d.ride(id, 'accept');
  await other.ride(id, 'cancel', 404);
  await r.ride(id, 'start', 403);
  await r.call('book', booking(), 409);
  await d.ride(id, 'finish', 409);
  await d.ride(id, 'start');
  await r.ride(id, 'cancel', 409);
  await d.ride(id, 'finish');
  await d.ride(id, 'finish', 409);
  await r.call('ride', { id, action: 'rate', rating: 5 });
  const receipt = (await r.state()).rides[0];
  assert.equal(receipt.status, 'completed');
  assert.equal(receipt.rating, 5);
  assert.equal(receipt.paid, estimate(order.from, order.to, order.vehicle).fare);
  assert.equal((await d.state()).user.stop, 'mall');
  await d.call('availability', { online: false });
});
test('nearest eligible driver gets first refusal, simultaneous accepts have one winner', async () => {
  const r = await account('rider'),
    d1 = await account('driver', 'auto'),
    d2 = await account('driver', 'auto'),
    wrong = await account('driver', 'premium');
  await online(d1);
  await online(d2, 'rose');
  await online(wrong);
  const { id } = await r.call('book', booking('auto'));
  assert.equal((await d1.state()).offers[0].id, id);
  assert.equal((await d2.state()).offers.length, 0);
  await wrong.ride(id, 'accept', 409);
  await d1.ride(id, 'decline');
  assert.equal((await d2.state()).offers[0].id, id);
  await r.ride(id, 'cancel');
  await d2.ride(id, 'accept', 409);
  const { id: next } = await r.call('book', booking('auto'));
  await db.query("UPDATE ride_requests SET requested_at=now()-interval '20 seconds' WHERE id=$1", [
    next,
  ]);
  const results = await Promise.allSettled([d1.ride(next, 'accept'), d2.ride(next, 'accept')]);
  assert.equal(results.filter((r) => r.status === 'fulfilled').length, 1);
  assert.match(results.find((r) => r.status === 'rejected').reason.message, /409/);
  await r.ride(next, 'cancel');
  assert.equal((await r.state()).rides[0].status, 'cancelled');
  assert.equal(
    (await db.query("SELECT id FROM trips WHERE ride_request_id=$1 AND status='cancelled'", [next])).rows
      .length,
    1,
  );
  await wrong.call('availability', { online: false });
});
test('stale heartbeats and expired requests are excluded', async () => {
  const r = await account('rider'),
    d = await account('driver', 'premium');
  await online(d);
  const { id } = await r.call('book', booking('premium'));
  await db.query("UPDATE drivers SET last_seen=now()-interval '1 minute' WHERE id=$1", [
    (await d.state()).user.id,
  ]);
  await d.ride(id, 'accept', 409);
  await db.query("UPDATE ride_requests SET expires_at=now()-interval '1 second' WHERE id=$1", [id]);
  assert.equal((await r.state()).rides[0].status, 'unmatched');
  await r.call('book', booking('premium'));
});
test('demo isolation, finish, cleanup and logout', async () => {
  const demo = client();
  await demo.call('demo', {});
  const { id } = await demo.call('book', booking('auto'));
  assert.equal((await demo.state()).rides[0].status, 'accepted');
  await demo.ride(id, 'start');
  await demo.ride(id, 'finish');
  await demo.call('logout', {});
  await cleanSessions(db);
  assert.equal((await db.query('SELECT id FROM ride_requests WHERE id=$1', [id])).rows.length, 0);
});
