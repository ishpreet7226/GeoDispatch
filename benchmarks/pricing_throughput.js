/**
 * GeoDispatch Pricing Service Throughput
 *
 * Goal: Verify pricing API serves > 10,000 RPS with < 5ms p99.
 * Virtual Users: 200
 * Duration:      1 minute
 * Action:        Each VU calls GET /pricing/surge continuously
 *
 * docs/benchmarks.md - Scenario 4: Pricing Service Throughput
 *
 * Expected results:
 *   - Throughput: > 10,000 RPS
 *   - HTTP p50: < 1ms
 *   - HTTP p99: < 5ms
 *   - Redis cache hit rate: > 99%
 */

import http from 'k6/http';
import { check } from 'k6';
import { Rate, Counter } from 'k6/metrics';

const errorRate = new Rate('errors');
const cacheHits = new Counter('pricing_cache_hits');

export const options = {
  vus: 200,
  duration: '1m',
  thresholds: {
    http_req_duration: ['p(50)<1', 'p(99)<5'],
    errors: ['rate<0.001'],
  },
};

// Target the pricing service HTTP endpoint directly for lowest overhead.
const PRICING_URL = __ENV.PRICING_URL || 'http://localhost:8084';

// Test with a handful of region IDs to stress the Redis cache.
const regions = ['9q8yy', '9q9h7', '9q8yx', '9q8yv', 'default'];

export default function () {
  const region = regions[__VU % regions.length];
  const res = http.get(`${PRICING_URL}/pricing/surge/${region}`);

  const ok = check(res, {
    'status 200': (r) => r.status === 200,
    'has multiplier': (r) => {
      try {
        const body = r.json();
        return typeof body.multiplier === 'number' && body.multiplier >= 1.0;
      } catch {
        return false;
      }
    },
  });
  errorRate.add(!ok);

  if (ok) {
    const body = res.json();
    if (body && body.is_cached) {
      cacheHits.add(1);
    }
  }
  // No sleep — maximum throughput test
}
