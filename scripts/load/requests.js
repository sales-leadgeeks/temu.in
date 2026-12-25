// k6 script: the requests of a busy evening, against scripts/load/data.sql.
// RATE is the number of requests per second over all kinds.
import http from 'k6/http';
import { check } from 'k6';

const base = __ENV.API || 'http://localhost:8081/api';
const rate = Number(__ENV.RATE || 100);
const duration = __ENV.DURATION || '2m';
const password = __ENV.PASSWORD;

const provider = (n) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const service = (n, k) => `00000000-0000-4000-9000-${String(n * 10 + k).padStart(12, '0')}`;
const pick = (list) => list[Math.floor(Math.random() * list.length)];
// Every fourth visitor looks at the busiest business.
const someProvider = () => (Math.random() < 0.25 ? 1 : 1 + Math.floor(Math.random() * 500));
const day = (offset) => new Date(Date.now() + offset * 86400000 + 7 * 3600000).toISOString().slice(0, 10);

// name: [share of all requests, function returning the request]
const kinds = {
  availability: [28, () => { const n = someProvider(); return [`/providers/${provider(n)}/availability?service_id=${service(n, 1)}&date=${day(1 + Math.floor(Math.random() * 40))}`]; }],
  calendar: [12, () => { const n = someProvider(); return [`/providers/${provider(n)}/availability/days?service_id=${service(n, 1)}&from=${day(0)}&to=${day(30)}`]; }],
  search: [18, () => [`/providers?${pick(['', 'category=kecantikan', `city=${encodeURIComponent('Jakarta Selatan')}`, 'q=Melati', 'q=potong', 'sort=rating', 'min_rating=4&max_price=100000', 'sort=price&page=5'])}`]],
  provider: [12, () => [`/providers/usaha-${someProvider()}`]],
  reviews: [6, () => [`/providers/${provider(someProvider())}/reviews`]],
  customer_bookings: [10, (s) => [`/bookings?limit=20`, pick(s.customers)]],
  provider_bookings: [6, (s) => { const o = pick(s.owners); return [`/providers/${provider(o.n)}/bookings?${pick(['', 'status=confirmed', 'q=Budi', 'page=20', `from=${day(0)}&to=${day(7)}`])}`, o.token]; }],
  customers: [2, (s) => { const o = pick(s.owners); return [`/providers/${provider(o.n)}/customers`, o.token]; }],
  analytics: [2, (s) => { const o = pick(s.owners); return [`/providers/${provider(o.n)}/analytics?from=${day(-90)}&to=${day(0)}`, o.token]; }],
  balance: [1, (s) => { const o = pick(s.owners); return [`/providers/${provider(o.n)}/balance`, o.token]; }],
  admin_lists: [2, (s) => [pick(['/admin/bookings', '/admin/bookings?q=Budi', '/admin/payments', '/admin/users?q=customer', '/admin/notifications', '/admin/payouts']), s.admin]],
  admin_overview: [1, (s) => [`/admin/overview?from=${day(-90)}&to=${day(0)}`, s.admin]],
};

const total = Object.values(kinds).reduce((sum, [share]) => sum + share, 0);
export const options = {
  scenarios: Object.fromEntries(Object.entries(kinds).map(([name, [share]]) => [name, {
    executor: 'constant-arrival-rate', exec: 'ask', env: { KIND: name }, tags: { kind: name }, duration,
    rate: Math.max(1, Math.round((rate * share * 10) / total)), timeUnit: '10s', preAllocatedVUs: 10, maxVUs: 100,
  }])),
  thresholds: {
    checks: ['rate>0.999'],
    dropped_iterations: ['count<10'],
    ...Object.fromEntries(Object.keys(kinds).map((name) => [`http_req_duration{kind:${name}}`, ['p(95)<300']])),
  },
  summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'],
};

export function setup() {
  const signIn = (email) => {
    const res = http.post(`${base}/auth/login`, JSON.stringify({ email, password }), { headers: { 'Content-Type': 'application/json' }, tags: { kind: 'sign_in' } });
    if (res.status !== 200) throw new Error(`${email}: ${res.status} ${res.body}`);
    return res.json('token');
  };
  return {
    admin: signIn('admin@load.test'),
    owners: [1, 1, 1, 2, 3].map((n) => ({ n, token: signIn(`owner${n}@load.test`) })),
    customers: [1, 2, 3, 4, 5].map((n) => signIn(`customer${n}@load.test`)),
  };
}

export function ask(s) {
  const [path, token] = kinds[__ENV.KIND][1](s);
  const res = http.get(base + path, { headers: token ? { Authorization: `Bearer ${token}` } : {}, tags: { name: __ENV.KIND } });
  if (!check(res, { 'status 200': (r) => r.status === 200 })) console.error(res.status, path, String(res.body).slice(0, 200));
}
