/**
 * GeoDispatch Smoke Test
 * 
 * Quick regression check — runs in CI on every PR.
 * Virtual Users: 10, Duration: 30s
 * 
 * Tests multiple services with granular p99 thresholds.
 */

import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate } from 'k6/metrics';

const errorRate = new Rate('errors');

export const options = {
  vus: 10,
  duration: '30s',
  thresholds: {
    'http_req_duration{type:auth}': ['p(99)<300'],
    'http_req_duration{type:driver_lookup}': ['p(99)<200'],
    'http_req_duration{type:ride_matching}': ['p(99)<12000'],
    'http_req_duration{type:pricing}': ['p(99)<50'],
    'http_req_duration{type:analytics}': ['p(99)<100'],
    errors: ['rate<0.01'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

function uid() {
  return `smoke-${__VU}-${Date.now()}`;
}

export default function () {
  const id = uid();

  // 1. Auth (Register + Login)
  const registerRes = http.post(
    `${BASE_URL}/riders/register`,
    JSON.stringify({
      name: `Smoke Rider ${id}`,
      email: `${id}@smoke.test`,
      password: 'smoke_password_123',
      phone: '+10000000000',
    }),
    { headers: { 'Content-Type': 'application/json' }, tags: { type: 'auth' } },
  );

  const regOk = check(registerRes, { 'register status is 201 or 200': (r) => r.status === 201 || r.status === 200 });
  errorRate.add(!regOk);
  if (!regOk) return;

  const loginRes = http.post(
    `${BASE_URL}/riders/login`,
    JSON.stringify({
      email: `${id}@smoke.test`,
      password: 'smoke_password_123',
    }),
    { headers: { 'Content-Type': 'application/json' }, tags: { type: 'auth' } },
  );

  const loginOk = check(loginRes, { 'login status is 200': (r) => r.status === 200 });
  errorRate.add(!loginOk);
  if (!loginOk) return;

  const body = loginRes.json();
  const token = body.token || (body.data && body.data.token);
  if (!token) {
    errorRate.add(1);
    return;
  }

  // 2. Driver Lookup
  const driverRes = http.get(
    `${BASE_URL}/drivers/nearby?lat=37.7749&lng=-122.4194`,
    { tags: { type: 'driver_lookup' } }
  );
  check(driverRes, { 'driver lookup 2xx': (r) => r.status >= 200 && r.status < 300 });

  // 3. Pricing
  const pricingRes = http.get(
    `${BASE_URL}/pricing/surge`,
    { tags: { type: 'pricing' } }
  );
  check(pricingRes, { 'pricing 2xx': (r) => r.status >= 200 && r.status < 300 });

  // 4. Ride Matching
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
      tags: { type: 'ride_matching' }
    },
  );
  check(rideRes, { 'ride request status 2xx': (r) => r.status >= 200 && r.status < 300 });

  // 5. Analytics
  const analyticsRes = http.get(
    `${BASE_URL}/analytics/summary`,
    { tags: { type: 'analytics' } }
  );
  check(analyticsRes, { 'analytics 2xx': (r) => r.status >= 200 && r.status < 300 });

  sleep(1);
}
