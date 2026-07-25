/**
 * GeoDispatch Driver Location Flood
 *
 * Goal: Measure maximum WebSocket location update throughput.
 * Virtual Users: 1,000 (simulating 1,000 online drivers)
 * Duration:      5 minutes
 * Rate:          Each VU sends 1 location update per 2 seconds → 500 msg/s sustained
 *
 * docs/benchmarks.md - Scenario 1: Driver Location Flood
 *
 * Expected results:
 *   - WS connections established: 1,000
 *   - Redis GEOADD p99: < 5ms
 *   - Goroutine count: ~3,000
 *   - Memory increase: ~100 bytes per driver
 */

import ws from 'k6/ws';
import { check, sleep } from 'k6';
import { Counter, Rate, Trend } from 'k6/metrics';

const wsConnectTime = new Trend('ws_connect_time_ms');
const wsMessagesTotal = new Counter('ws_messages_sent');
const wsErrors = new Rate('ws_errors');

export const options = {
  vus: 1000,
  duration: '5m',
  thresholds: {
    ws_connect_time_ms: ['p(99)<500'],
    ws_errors: ['rate<0.01'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const WS_URL = BASE_URL.replace('http://', 'ws://').replace('https://', 'wss://');

export function setup() {
  // Pre-register 1000 drivers — run once before VUs start.
  // In practice, populate via seed.sh or a one-time registration loop.
  return {};
}

export default function () {
  const driverToken = __ENV[`DRIVER_TOKEN_${__VU}`] || 'test-driver-token';

  const start = Date.now();
  const res = ws.connect(
    `${WS_URL}/ws/driver`,
    { headers: { Authorization: `Bearer ${driverToken}` } },
    function (socket) {
      wsConnectTime.add(Date.now() - start);

      socket.on('open', function () {
        // Send location updates every 2 seconds for the duration of the VU.
        let updates = 0;
        const interval = socket.setInterval(function () {
          const lat = 37.77 + (Math.random() - 0.5) * 0.1;
          const lng = -122.42 + (Math.random() - 0.5) * 0.1;
          socket.send(
            JSON.stringify({
              type: 'location_update',
              lat: lat,
              lng: lng,
              heading: Math.floor(Math.random() * 360),
              speed_kmh: 20 + Math.random() * 30,
            }),
          );
          wsMessagesTotal.add(1);
          updates++;

          // Stop after 150 updates (5 min / 2s).
          if (updates >= 150) {
            socket.clearInterval(interval);
            socket.close();
          }
        }, 2000);
      });

      socket.on('error', function (e) {
        wsErrors.add(1);
      });
    },
  );

  check(res, { 'ws connected': (r) => r && r.status === 101 });
}
