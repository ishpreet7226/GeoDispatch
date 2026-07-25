/**
 * GeoDispatch Concurrent Matching Stress
 *
 * Goal: Verify ZERO double-bookings under high concurrent match attempts.
 * Pre-condition: 50 drivers online
 * Virtual Users: 200 riders (all sending simultaneously, no think time)
 * Duration:      2 minutes
 *
 * docs/benchmarks.md - Scenario 3: Concurrent Matching Stress
 *
 * Correctness check (run after benchmark):
 *   SELECT driver_id, COUNT(*) as trips
 *   FROM trips WHERE status NOT IN ('cancelled', 'completed')
 *   GROUP BY driver_id HAVING COUNT(*) > 1;
 *   -- must return 0 rows
 *
 * Expected results:
 *   - Double-bookings: 0 (hard requirement)
 *   - Lock contention rate: < 30%
 *   - Matching p99: < 400ms
 */

import http from 'k6/http';
import { check } from 'k6';
import { Rate, Counter } from 'k6/metrics';

const errorRate = new Rate('errors');
const matchedCount = new Counter('matched_rides');
const unmatchedCount = new Counter('unmatched_rides');

export const options = {
  vus: 200,
  duration: '2m',
  thresholds: {
    http_req_duration: ['p(99)<400'],
    errors: ['rate<0.1'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

let riderToken = null;

export default function () {
  if (!riderToken) {
    const id = `stress-${__VU}-${Date.now()}`;
    const reg = http.post(
      `${BASE_URL}/riders/register`,
      JSON.stringify({
        name: `Stress Rider ${id}`,
        email: `${id}@stress.test`,
        password: 'stress_pass_123',
        phone: '+10000000002',
      }),
      { headers: { 'Content-Type': 'application/json' } },
    );
    if (reg.status !== 201 && reg.status !== 200) {
      errorRate.add(1);
      return;
    }
    const body = reg.json();
    riderToken = body.token || (body.data && body.data.token);
  }

  if (!riderToken) {
    errorRate.add(1);
    return;
  }

  // Fixed pickup location so all 200 VUs compete for the same 50 drivers.
  const rideRes = http.post(
    `${BASE_URL}/rides`,
    JSON.stringify({
      pickup_lat: 37.7749,
      pickup_lng: -122.4194,
      dropoff_lat: 37.7849,
      dropoff_lng: -122.4094,
      vehicle_type: 'standard',
    }),
    {
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${riderToken}`,
      },
    },
  );

  const ok = check(rideRes, {
    'ride response 2xx': (r) => r.status >= 200 && r.status < 300,
  });
  errorRate.add(!ok);

  if (ok) {
    const body = rideRes.json();
    if (body && body.status === 'matched') {
      matchedCount.add(1);
    } else {
      unmatchedCount.add(1);
    }
  }
  // No sleep — maximum concurrency
}
