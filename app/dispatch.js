import { one, check } from './db.js';
import { estimate, stops } from '../web/city.js';

const uuid = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/i;
const stale = 'This ride has changed. Refresh to see the latest status.';
const requireRole = (user, role) =>
  check(user.role === role, 403, 'This action is unavailable for your account.');
const pending = "r.status='pending' AND r.expires_at>now()";
const freeDriver =
  "d.status='online' AND d.last_seen>now()-interval '45 seconds' AND NOT EXISTS (SELECT 1 FROM trips t WHERE t.driver_id=d.id AND t.status IN ('accepted','in_progress'))";

// Only the nearest eligible driver sees a new offer for 15 seconds. Then open it to
// all eligible drivers within 8 km. Re-evaluate both visibility and distance on accept.
const dist = `((d.latitude-r.pickup_lat)*111.19)^2+((d.longitude-r.pickup_lng)*95.55)^2`;
async function offers(db, user, requestId = null) {
  const { rows } = await db.query(
    `WITH fleet AS (
      SELECT d.id,d.vehicle_type,p.latitude,p.longitude FROM drivers d
      JOIN jsonb_to_recordset($1::jsonb) AS p(id text,latitude float8,longitude float8) ON p.id=d.stop_id
      WHERE ${freeDriver} AND d.vehicle_type=$2
    ), ranked AS (
      SELECT r.id,r.metadata,r.requested_at,r.expires_at,d.id driver_id,${dist} AS dist2,
        row_number() OVER(PARTITION BY r.id ORDER BY ${dist},d.id) AS rank
      FROM ride_requests r JOIN fleet d ON d.vehicle_type=r.vehicle_type
      WHERE ${pending} AND r.booking_key IS NOT NULL AND r.metadata->>'demo'='false'
        AND ($4::uuid IS NULL OR r.id=$4) AND ${dist}<=64
        AND NOT EXISTS (SELECT 1 FROM declined_requests x WHERE x.request_id=r.id AND x.driver_id=d.id)
    )
    SELECT id,metadata,expires_at,round(sqrt(dist2)::numeric,1)::float8 AS distance FROM ranked
    WHERE driver_id=$3 AND (rank=1 OR requested_at<=now()-interval '15 seconds')
    ORDER BY requested_at LIMIT 10`,
    [places, user.vehicle, user.id, requestId],
  );
  return rows.map((r) => ({
    id: r.id,
    quote: r.metadata.quote,
    distance: r.distance,
    expires: r.expires_at,
  }));
}
const places = JSON.stringify(
  Object.values(stops).map((s) => ({ id: s.id, latitude: s.lat, longitude: s.lng })),
);

async function createTrip(tx, id, driver) {
  const trip = await one(
    tx,
    `INSERT INTO trips (ride_request_id,rider_id,driver_id,pickup_lat,pickup_lng,
      dropoff_lat,dropoff_lng,requested_at,accepted_at,base_fare)
    SELECT id,rider_id,$2,pickup_lat,pickup_lng,dropoff_lat,dropoff_lng,requested_at,now(),
      (metadata->'quote'->>'fare')::numeric
    FROM ride_requests r WHERE id=$1 AND ${pending} RETURNING id`,
    [id, driver],
  );
  check(trip, 409, stale);
}

export async function book(tx, user, body) {
  requireRole(user, 'rider');
  const { from, to, vehicle, key } = body;
  check([from, to, vehicle, key].every((v) => typeof v === 'string') && uuid.test(key));
  const quote = estimate(from, to, vehicle);
  check(quote, 400, 'Select two different stops and a vehicle.');
  // Serialize retries for the same rider before checking the idempotency key.
  await tx.query('SELECT id FROM riders WHERE id=$1 FOR UPDATE', [user.id]);
  const prev = await one(
    tx,
    'SELECT id, metadata FROM ride_requests WHERE rider_id=$1 AND booking_key=$2',
    [user.id, key],
  );
  if (prev) {
    check(
      ['from', 'to', 'vehicle'].every((k) => prev.metadata.quote[k] === quote[k]),
      409,
      'This booking key was already used.',
    );
    return { id: prev.id };
  }
  await tx.query(
    "UPDATE ride_requests SET status='unmatched' WHERE rider_id=$1 AND status='pending' AND expires_at<=now()",
    [user.id],
  );
  const a = stops[from],
    b = stops[to];
  const row = await one(
    tx,
    `INSERT INTO ride_requests (rider_id,booking_key,pickup_lat,pickup_lng,
    dropoff_lat,dropoff_lng,vehicle_type,surge_multiplier,expires_at,metadata)
    VALUES($1,$2,$3,$4,$5,$6,$7,1,now()+interval '2 minutes',$8::jsonb) RETURNING id`,
    [
      user.id,
      key,
      a.lat,
      a.lng,
      b.lat,
      b.lng,
      vehicle,
      JSON.stringify({ quote, demo: !!user.demoDriver }),
    ],
  );
  if (user.demoDriver) await createTrip(tx, row.id, user.demoDriver);
  return row;
}

export async function presence(tx, user, body) {
  requireRole(user, 'driver');
  if (body.heartbeat === true) {
    await tx.query(
      "UPDATE drivers SET last_seen=now() WHERE id=$1 AND status='online' AND last_seen>now()-interval '45 seconds'",
      [user.id],
    );
    return;
  }
  check(
    typeof body.online === 'boolean' &&
      (!body.online || (typeof body.stop === 'string' && Object.hasOwn(stops, body.stop))),
  );
  await tx.query(
    `UPDATE drivers SET status=$1,stop_id=coalesce($2,stop_id),last_seen=now(),updated_at=now() WHERE id=$3`,
    [body.online ? 'online' : 'offline', body.online ? body.stop : null, user.id],
  );
}

export async function act(tx, user, { id, action, rating }) {
  check(typeof id === 'string' && uuid.test(id));
  if (action === 'accept' || action === 'decline') {
    requireRole(user, 'driver');
    await tx.query('SELECT id FROM drivers WHERE id=$1 FOR UPDATE', [user.id]);
    await tx.query('SELECT id FROM ride_requests WHERE id=$1 FOR UPDATE', [id]);
    check((await offers(tx, user, id)).length, 409, stale);
    if (action === 'accept') await createTrip(tx, id, user.id);
    else await tx.query('INSERT INTO declined_requests VALUES($1,$2)', [id, user.id]);
    return;
  }
  const row = await one(
    tx,
    `SELECT r.*,t.id AS trip_id,t.driver_id,t.status AS trip_status
    FROM ride_requests r LEFT JOIN trips t ON t.ride_request_id=r.id
    WHERE r.id=$1 AND r.booking_key IS NOT NULL AND ${user.role === 'driver' ? 't.driver_id' : 'r.rider_id'}=$2
    FOR UPDATE OF r`,
    [id, user.id],
  );
  check(row, 404, 'Ride not found.');
  if (action === 'rate') {
    requireRole(user, 'rider');
    check(Number.isInteger(rating) && rating >= 1 && rating <= 5);
    check(row.trip_status === 'completed', 409, stale);
    await tx.query('UPDATE trips SET rating=$2 WHERE id=$1', [row.trip_id, rating]);
    return;
  }
  if (action === 'cancel' && row.status === 'pending') {
    check(
      await one(
        tx,
        `UPDATE ride_requests r SET status='cancelled' WHERE id=$1 AND ${pending} RETURNING id`,
        [id],
      ),
      409,
      stale,
    );
    return;
  }
  if (action !== 'cancel')
    check(
      user.role === 'driver' || (user.demoDriver === row.driver_id && !!user.demoDriver),
      403,
      'Only the assigned driver can do this.',
    );
  const transitions = {
    start: ['accepted', "status='in_progress',started_at=now()"],
    finish: ['in_progress', "status='completed',completed_at=now(),final_fare=base_fare"],
    cancel: [
      'accepted',
      "status='cancelled',cancelled_at=now(),cancel_reason='Cancelled before pickup'",
    ],
  };
  check(typeof action === 'string' && Object.hasOwn(transitions, action));
  const [expected, change] = transitions[action];
  check(row.trip_status === expected, 409, stale);
  check(
    await one(
      tx,
      `UPDATE trips SET ${change},version=version+1 WHERE id=$1 AND status=$2 RETURNING id`,
      [row.trip_id, expected],
    ),
    409,
    stale,
  );
  if (action === 'finish' && !user.demoDriver) {
    await tx.query('UPDATE drivers SET stop_id=$2 WHERE id=$1', [row.driver_id, row.metadata.quote.to]);
  }
}

export async function state(db, user) {
  if (!user) return { user: null, rides: [], offers: [] };
  const driver = user.role === 'driver';
  const { rows } = await db.query(
    `SELECT r.id,r.metadata->'quote' AS quote,r.requested_at AS created,r.expires_at AS expires,
    coalesce(t.status, CASE WHEN r.status='pending' AND r.expires_at<=now() THEN 'unmatched' ELSE r.status END) AS status,
    t.started_at AS started,t.completed_at AS completed,t.rating,t.version,t.final_fare::int AS paid,
    ${driver ? 'p' : 'd'}.name AS partner, CASE WHEN t.status='accepted' THEN d.stop_id END AS "driverStop"
    FROM ride_requests r LEFT JOIN trips t ON t.ride_request_id=r.id
    LEFT JOIN drivers d ON d.id=t.driver_id JOIN riders p ON p.id=r.rider_id
    WHERE ${driver ? 't.driver_id' : 'r.rider_id'}=$1 AND r.booking_key IS NOT NULL
    ORDER BY (r.status IN ('matched','pending')) DESC,r.requested_at DESC LIMIT 40`,
    [user.id],
  );
  const active = rows.some((r) => ['accepted', 'in_progress'].includes(r.status));
  const { demoDriver, ...profile } = user;
  return {
    user: { ...profile, demo: !!demoDriver },
    rides: rows,
    offers: driver && user.online && !active ? await offers(db, user) : [],
  };
}
