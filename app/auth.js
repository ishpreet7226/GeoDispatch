import { randomBytes, randomUUID, createHash } from 'node:crypto';
import { one, check } from './db.js';
import { vehicles } from '../web/city.js';

const digest = (token) => createHash('sha256').update(token).digest('hex');
export const sessionToken = (req) => req.headers.cookie?.match(/(?:^|;\s*)gd=([\da-f]{64})(?:;|$)/)?.[1];
export const cookie = (token, secure) =>
  'gd=' +
  token +
  '; Path=/; HttpOnly; SameSite=Lax; Max-Age=' +
  (token ? 86400 : 0) +
  (secure ? '; Secure' : '');

export async function identity(db, token) {
  if (!token) return null;
  const row = await one(
    db,
    `SELECT coalesce(r.id,d.id) id,coalesce(r.name,d.name) name,
    CASE WHEN d.id IS NULL THEN 'rider' ELSE 'driver' END role,
    d.vehicle_type vehicle,d.stop_id stop,coalesce(d.status='online' AND d.last_seen>now()-interval '45 seconds',false) online,
    s.demo_driver_id AS "demoDriver"
    FROM web_sessions s LEFT JOIN riders r ON r.id=s.rider_id LEFT JOIN drivers d ON d.id=s.driver_id
    WHERE s.token_hash=$1 AND s.expires_at>now()`,
    [digest(token)],
  );
  return row ?? null;
}

export async function signOut(tx, token) {
  if (!token) return;
  const old = await one(
    tx,
    'UPDATE web_sessions SET expires_at=now() WHERE token_hash=$1 RETURNING driver_id',
    [digest(token)],
  );
  if (old?.driver_id)
    await tx.query("UPDATE drivers SET status='offline',last_seen=NULL WHERE id=$1", [old.driver_id]);
}

export async function signIn(tx, mode, body, previous) {
  const token = randomBytes(32).toString('hex');
  let rider = null,
    driver = null,
    demo = null;
  if (mode === 'demo') {
    const id = randomUUID();
    rider = (
      await one(tx, "INSERT INTO riders(name,email,password_hash) VALUES('Guest',$1,'!') RETURNING id", [
        id + '@rider.invalid',
      ])
    ).id;
    demo = (
      await one(
        tx,
        "INSERT INTO drivers(name,email,password_hash) VALUES('Aman · Demo',$1,'!') RETURNING id",
        [id + '@driver.invalid'],
      )
    ).id;
  } else {
    const { role, password, vehicle } = body;
    const email = typeof body.email === 'string' ? body.email.trim().toLowerCase() : '';
    check(['driver', 'rider'].includes(role));
    check(
      /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email) && email.length <= 254 && !email.endsWith('.invalid'),
      400,
      'Enter a valid email address.',
    );
    check(
      typeof password === 'string' &&
        password.length >= 8 &&
        Buffer.byteLength(password) <= 72 &&
        !password.includes('\0'),
      400,
      'Use a password of 8 to 72 bytes.',
    );
    const table = role === 'rider' ? 'riders' : 'drivers';
    let user;
    if (mode === 'register') {
      const name = typeof body.name === 'string' ? body.name.trim() : '';
      check(name.length >= 2 && name.length <= 60, 400, 'Use a name of 2 to 60 characters.');
      const args = [name, email, password];
      if (role === 'driver') {
        check(
          typeof vehicle === 'string' && Object.hasOwn(vehicles, vehicle),
          400,
          'Choose your vehicle.',
        );
        args.push(vehicle);
      }
      user = await one(
        tx,
        `INSERT INTO ${table}(name,email,password_hash${role === 'driver' ? ',vehicle_type' : ''})
        VALUES ($1,$2,crypt($3,gen_salt('bf',10))${role === 'driver' ? ',$4' : ''}) ON CONFLICT(email) DO NOTHING RETURNING id`,
        args,
      );
      check(user, 409, 'This email is registered. Sign in to continue.');
    } else {
      user = await one(
        tx,
        `SELECT id FROM ${table} WHERE email=$1 AND password_hash=crypt($2,password_hash)`,
        [email, password],
      );
      check(user, 401, 'Check the account type, email and password.');
    }
    if (role === 'rider') rider = user.id;
    else driver = user.id;
  }
  await signOut(tx, previous);
  await tx.query(
    'INSERT INTO web_sessions(token_hash,rider_id,driver_id,demo_driver_id) VALUES($1,$2,$3,$4)',
    [digest(token), rider, driver, demo],
  );
  return token;
}

// Demo accounts are isolated and disposable. Never infer demo ownership from an email.
export async function cleanSessions(db) {
  await db.transaction(async (tx) => {
    const { rows } = await tx.query(
      `DELETE FROM web_sessions WHERE expires_at<=now() RETURNING rider_id,demo_driver_id`,
    );
    for (const row of rows.filter((r) => r.demo_driver_id)) {
      await tx.query('DELETE FROM trips WHERE rider_id=$1 AND driver_id=$2', [
        row.rider_id,
        row.demo_driver_id,
      ]);
      await tx.query('DELETE FROM ride_requests WHERE rider_id=$1', [row.rider_id]);
      await tx.query('DELETE FROM drivers WHERE id=$1', [row.demo_driver_id]);
      await tx.query('DELETE FROM riders WHERE id=$1', [row.rider_id]);
    }
  });
}
