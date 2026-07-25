/**
 * GeoDispatch Ride Request Burst
 *
 * Goal: Measure end-to-end ride request latency under concurrent load.
 * Pre-condition: 500 simulated drivers online (run driver_location_flood.js first)
 * Virtual Users: 200 riders
 * Duration:      3 minutes
 * Think time:    2 seconds between requests per VU
 * Peak rate:     ~100 ride requests/second
 *
 * docs/benchmarks.md - Scenario 2: Ride Request Burst
 *
 * Expected results:
 *   - HTTP POST p99: < 150ms
 *   - Match success rate: > 95%
 *   - End-to-end match time p99: < 500ms
 */

import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate, Trend } from 'k6/metrics';

const errorRate = new Rate('errors');
const matchSuccessRate = new Rate('match_success');
const e2eLatency = new Trend('e2e_match_latency_ms');

export const options = {
  vus: 200,
  duration: '3m',
  thresholds: {
    http_req_duration: ['p(99)<150'],
    errors: ['rate<0.05'],
    match_success: ['rate>0.95'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

// Rider pool: each VU registers once and reuses its token.
let riderToken = null;

export function setup() {
  return {};
}

export default function () {
  // Lazy registration: register once per VU.
  if (!riderToken) {
    const id = `burst-rider-${__VU}-${__ITER}`;
    const reg = http.post(
      `${BASE_URL}/riders/register`,
      JSON.stringify({
        name: `Burst Rider ${id}`,
        email: `${id}@burst.test`,
        password: 'burst_pass_123',
        phone: '+10000000001',
      }),
      { headers: { 'Content-Type': 'application/json' } },
    );
    if (reg.status !== 201 && reg.status !== 200) {
      errorRate.add(1);
      sleep(2);
      return;
    }
    const body = reg.json();
    riderToken = body.token || (body.data && body.data.token);
  }

  if (!riderToken) {
    errorRate.add(1);
    sleep(2);
    return;
  }

  const requestStart = Date.now();
  const rideRes = http.post(
    `${BASE_URL}/rides`,
    JSON.stringify({
      pickup_lat: 37.7749 + (Math.random() - 0.5) * 0.05,
      pickup_lng: -122.4194 + (Math.random() - 0.5) * 0.05,
      dropoff_lat: 37.7849 + (Math.random() - 0.5) * 0.05,
      dropoff_lng: -122.4094 + (Math.random() - 0.5) * 0.05,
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
    'ride request 2xx': (r) => r.status >= 200 && r.status < 300,
  });
  errorRate.add(!ok);

  if (ok) {
    const body = rideRes.json();
    const matched = body && body.status === 'matched';
    matchSuccessRate.add(matched);

    if (matched) {
      e2eLatency.add(Date.now() - requestStart);
    }
  }

  sleep(2);
}
