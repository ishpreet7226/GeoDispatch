/**
 * GeoDispatch Smoke Test
 * 
 * Quick regression check — runs in CI on every PR.
 * Virtual Users: 10, Duration: 30s
 * Pass criteria: error rate < 1%, HTTP p99 < 500ms
 * 
 * docs/benchmarks.md - Scenario 5: Smoke Test
 */

import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate } from 'k6/metrics';

const errorRate = new Rate('errors');

export const options = {
  vus: 10,
  duration: '30s',
  thresholds: {
    http_req_duration: ['p(99)<500'],
    errors: ['rate<0.01'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

// Unique suffix per VU to avoid collisions.
function uid() {
  return `smoke-${__VU}-${Date.now()}`;
}

export default function () {
  // 1. Register a rider
  const id = uid();
  const registerRes = http.post(
    `${BASE_URL}/riders/register`,
    JSON.stringify({
      name: `Smoke Rider ${id}`,
      email: `${id}@smoke.test`,
      password: 'smoke_password_123',
      phone: '+10000000000',
    }),
    { headers: { 'Content-Type': 'application/json' } },
  );

  const ok = check(registerRes, {
    'register status is 201 or 200': (r) => r.status === 201 || r.status === 200,
  });
  errorRate.add(!ok);
  if (!ok) {
    return;
  }

  const body = registerRes.json();
  const token = body.token || (body.data && body.data.token);
  if (!token) {
    errorRate.add(1);
    return;
  }

  // 2. POST a ride request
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
        Authorization: `Bearer ${token}`,
      },
    },
  );

  const rideOk = check(rideRes, {
    'ride request status 2xx': (r) => r.status >= 200 && r.status < 300,
  });
  errorRate.add(!rideOk);

  sleep(1);
}
