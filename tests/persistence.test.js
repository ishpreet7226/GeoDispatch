import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, rm } from 'node:fs/promises';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { openDatabase, migrate, one } from '../app/db.js';
import { signIn, identity } from '../app/auth.js';
import { book } from '../app/dispatch.js';
import { randomUUID } from 'node:crypto';

test('local database preserves an assigned trip and its session across restarts', async () => {
  const folder = await mkdtemp(join(tmpdir(), 'dispatch-data-'));
  let db;
  try {
    db = await openDatabase(null, folder);
    await migrate(db);
    const token = await db.transaction((tx) => signIn(tx, 'demo', {}));
    const profile = await identity(db, token);
    const { id } = await db.transaction((tx) =>
      book(tx, profile, { key: randomUUID(), from: 'rose', to: 'pu', vehicle: 'auto' }),
    );
    await db.close();
    db = undefined;
    db = await openDatabase(null, folder);
    await migrate(db);
    assert.deepEqual(await identity(db, token), profile);
    assert.equal(
      (await one(db, 'SELECT status FROM trips WHERE ride_request_id=$1', [id])).status,
      'accepted',
    );
  } finally {
    await db?.close();
    await rm(folder, { recursive: true, force: true });
  }
});
test('SQL also enforces trip safety for direct inserts from the distributed services', async () => {
  const db = await openDatabase(null, 'memory://');
  try {
    await migrate(db);
    const driver = (
      await one(db, "INSERT INTO drivers(name,email,password_hash) VALUES ('a','a','!') RETURNING id")
    ).id;
    const createRequest = async (name) => {
      const { id } = await one(
        db,
        "INSERT INTO riders(name,email,password_hash) VALUES ($1,$1,'!') RETURNING id",
        [name],
      );
      return (
        await one(
          db,
          'INSERT INTO ride_requests(rider_id,pickup_lat,pickup_lng,dropoff_lat,dropoff_lng) VALUES ($1,30,76,30.1,76.1) RETURNING id',
          [id],
        )
      ).id;
    };
    const accept = (id) =>
      one(
        db,
        `INSERT INTO trips(ride_request_id,rider_id,driver_id,pickup_lat,pickup_lng,dropoff_lat,dropoff_lng)
       SELECT id,rider_id,$2,pickup_lat,pickup_lng,dropoff_lat,dropoff_lng FROM ride_requests WHERE id=$1 RETURNING id`,
        [id, driver],
      );
    const a = await createRequest('first'),
      b = await createRequest('second');
    const trip = await accept(a);
    await assert.rejects(accept(b), { code: '23505' });
    await db.query("UPDATE trips SET status='cancelled' WHERE id=$1", [trip.id]);
    assert.equal(
      (await one(db, 'SELECT status FROM ride_requests WHERE id=$1', [a])).status,
      'cancelled',
    );
    await db.query("UPDATE ride_requests SET status='cancelled' WHERE id=$1", [b]);
    await assert.rejects(accept(b), { code: 'P0001' });
    const c = await createRequest('third');
    assert.ok((await accept(c)).id);
  } finally {
    await db.close();
  }
});
