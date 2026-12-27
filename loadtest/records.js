import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE_URL = __ENV.AQUEDUCT_URL || 'http://localhost:8080';
const API_KEY = __ENV.AQUEDUCT_API_KEY || '';

export const options = {
  stages: [
    { duration: '30s', target: 10 },
    { duration: '1m', target: 50 },
    { duration: '30s', target: 0 },
  ],
  thresholds: {
    http_req_failed: ['rate<0.001'],
    http_req_duration: ['p(95)<250'],
  },
};

export default function () {
  const res = http.get(`${BASE_URL}/v1/records?limit=50`, {
    headers: {
      Authorization: `Bearer ${API_KEY}`,
    },
  });
  check(res, {
    'status is 200': (r) => r.status === 200,
    'has data array': (r) => Array.isArray(r.json('data')),
  });
  sleep(0.2);
}
