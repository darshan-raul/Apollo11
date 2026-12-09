// Learner example for docs/operate/k6.md: an open-loop ramp across the six
// seeded routes and several dates, tagged per route, with per-route
// thresholds and separate latency trends for cache HIT and MISS responses.
//
// Env knobs: BASE_URL (default http://localhost:18083), HOST_HEADER,
// PEAK (req/s, default 60), RAMP / HOLD (durations), DAYS (dates spread, 7),
// MAX_VUS (100), SUMMARY (JSON summary path, routes-summary.json).
import http from 'k6/http';
import { check, fail } from 'k6';
import { Rate, Trend } from 'k6/metrics';

const BASE_URL = (__ENV.BASE_URL || 'http://localhost:18083').replace(/\/$/, '');
const HOST_HEADER = __ENV.HOST_HEADER || 'search.apollo.local';
const PEAK = Number(__ENV.PEAK || 60);
const DAYS = Number(__ENV.DAYS || 7);

// Same six routes as search.js; flight seeds each for days 0..30 after seeding.
const ROUTES = [
  ['BOM', 'SIN'], ['SIN', 'BOM'], ['DEL', 'DXB'],
  ['DXB', 'DEL'], ['BOM', 'LHR'], ['DEL', 'JFK'],
];
const DATES = Array.from({ length: DAYS }, (_, i) =>
  new Date(Date.now() + i * 86400000).toISOString().slice(0, 10));

const cacheHitRate = new Rate('cache_hit_rate');
const hitDuration = new Trend('search_hit_duration', true);   // true = time values (ms)
const missDuration = new Trend('search_miss_duration', true);

export const options = {
  scenarios: {
    ramp: {
      executor: 'ramping-arrival-rate',   // open loop: arrivals do not wait for replies
      startRate: 5,
      timeUnit: '1s',
      preAllocatedVUs: 20,
      maxVUs: Number(__ENV.MAX_VUS || 100),
      stages: [
        { target: PEAK, duration: __ENV.RAMP || '1m' },
        { target: PEAK, duration: __ENV.HOLD || '2m' },
        { target: 0, duration: '30s' },
      ],
    },
  },
  thresholds: {
    // Stop early if the target is clearly broken instead of hammering it.
    http_req_failed: [{ threshold: 'rate<0.01', abortOnFail: true, delayAbortEval: '10s' }],
    checks: ['rate>0.99'],
    // Thresholds on tagged sub-metrics: one line per route you care about.
    'http_req_duration{route:BOM-SIN}': ['p(95)<200'],
    'http_req_duration{route:DEL-JFK}': ['p(95)<200'],
    search_miss_duration: ['p(95)<500'],
    dropped_iterations: ['count<10'],
  },
};

function url(route, date) {
  return `${BASE_URL}/api/search?origin=${route[0]}&destination=${route[1]}&date=${date}`;
}

export function setup() {
  const res = http.get(url(ROUTES[0], DATES[0]), { headers: { Host: HOST_HEADER } });
  if (res.status !== 200) fail(`setup: HTTP ${res.status} from ${BASE_URL}; check BASE_URL and the port-forward`);
}

export default function () {
  const route = ROUTES[Math.floor(Math.random() * ROUTES.length)];
  const date = DATES[Math.floor(Math.random() * DATES.length)];
  const name = `${route[0]}-${route[1]}`;
  const res = http.get(url(route, date), {
    headers: { Host: HOST_HEADER, Accept: 'application/json' },
    // `name` groups URLs so each date does not become its own time series.
    tags: { route: name, name: `search ${name}` },
  });
  const state = res.headers['X-Cache'];
  check(res, {
    'status 200': (r) => r.status === 200,
    'has results': (r) => { try { return r.json().total > 0; } catch (_) { return false; } },
  }, { route: name });
  cacheHitRate.add(state === 'HIT');
  if (state === 'HIT') hitDuration.add(res.timings.duration, { route: name });
  if (state === 'MISS') missDuration.add(res.timings.duration, { route: name });
}

export function handleSummary(data) {
  const m = data.metrics;
  const p95 = (k) => (m[k] && m[k].values['p(95)'] !== undefined
    ? `${m[k].values['p(95)'].toFixed(1)} ms` : 'n/a');
  const lines = [
    `requests         ${m.http_reqs ? m.http_reqs.values.count : 0}`,
    `failed rate      ${m.http_req_failed ? (m.http_req_failed.values.rate * 100).toFixed(2) + '%' : 'n/a'}`,
    `cache hit rate   ${m.cache_hit_rate ? (m.cache_hit_rate.values.rate * 100).toFixed(1) + '%' : 'n/a'}`,
    `p95 all          ${p95('http_req_duration')}`,
    `p95 HIT / MISS   ${p95('search_hit_duration')} / ${p95('search_miss_duration')}`,
    `dropped iters    ${m.dropped_iterations ? m.dropped_iterations.values.count : 0}`,
  ];
  for (const [metric, v] of Object.entries(m)) {
    if (!v.thresholds) continue;
    for (const [expr, r] of Object.entries(v.thresholds)) {
      lines.push(`${r.ok ? 'PASS' : 'FAIL'}  ${metric}  ${expr}`);
    }
  }
  return {
    stdout: lines.join('\n') + '\n',
    [__ENV.SUMMARY || 'routes-summary.json']: JSON.stringify(data, null, 2),
  };
}
