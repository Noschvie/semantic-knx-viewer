// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Local test double only: a small semantic-knx-gateway with the endpoints of
// phase 4 (token, health, stats, events per hour, most active datapoints).
// Events are dated relative to now: one burst in the first hour after local
// midnight of Europe/Vienna, so a day that is cut at UTC instead of local time
// shows on the wrong date. /test/scenario switches endpoints to errors or
// slow answers, /test/requests lists the requests per path.
const http = require('node:http');

const port = 4188;
const clientId = 'semantic-knx-viewer';
const clientSecret = 'e2e-gateway-secret';
const zone = 'Europe/Vienna';
const burst = 7;

let tokens = new Set();
let issued = 0;
let requests = {};
let scenario = { fail: [], slowMs: 0 };

const hourInZone = new Intl.DateTimeFormat('en-GB', { timeZone: zone, hour: 'numeric', hourCycle: 'h23' });
const localHour = (date) => Number(hourInZone.format(date));

function json(res, status, value, type = 'application/json') {
  res.writeHead(status, { 'content-type': type, 'cache-control': 'no-store' });
  res.end(JSON.stringify(value));
}

function eventStats(hours) {
  const now = new Date();
  const since = new Date(now.getTime() - hours * 3600_000);
  const hourly = [];
  let total = 0;
  const current = new Date(Math.floor(now.getTime() / 3600_000) * 3600_000);
  for (let hour = current; hour.getTime() + 3600_000 > since.getTime(); hour = new Date(hour.getTime() - 3600_000)) {
    if (localHour(hour) !== 0) continue;
    total += burst;
    hourly.push({ hourISO: hour.toISOString(), count: burst });
  }
  return {
    period: { hours, sinceISO: since.toISOString() },
    summary: { total_events: total },
    hourly,
  };
}

const top = [
  { id: 'dp-1', ga: '1/1/1', datapointId: 'DPST-1-1', eventCount: 900, datapointName: 'Living room light', currentValue: 'on' },
  { id: 'dp-2', ga: '1/1/2', datapointId: 'DPST-9-1', eventCount: 700, datapointName: '<b>Hostile</b> name', currentValue: '21.5' },
  { id: null, ga: '1/1/3', datapointId: 'DPST-5-1', eventCount: 500, datapointName: 'No id', currentValue: 'N/A' },
  { id: 'dp-4', ga: '1/1/4', datapointId: 'DPST-1-1', eventCount: 300, datapointName: 'Hall', currentValue: 'off' },
  { id: 'dp-5', ga: '1/1/5', datapointId: 'DPST-1-1', eventCount: 1, datapointName: 'Cellar',
    // A long value without spaces: the narrow layouts must wrap it.
    currentValue: 'Ventilation-stage-three-boost-mode-active-until-manual-reset' },
];

async function route(req, res) {
  const url = new URL(req.url, `http://127.0.0.1:${port}`);
  const path = url.pathname;

  if (path === '/test/health') return json(res, 200, { ok: true });
  if (path === '/test/requests') return json(res, 200, requests);
  if (path === '/test/reset') {
    scenario = { fail: [], slowMs: 0 };
    requests = {};
    return json(res, 200, scenario);
  }
  if (path === '/test/scenario' && req.method === 'POST') {
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    scenario = { fail: [], slowMs: 0, ...JSON.parse(Buffer.concat(chunks).toString() || '{}') };
    return json(res, 200, scenario);
  }

  requests[path] = (requests[path] ?? 0) + 1;

  if (path === '/oauth/access' && req.method === 'POST') {
    const basic = 'Basic ' + Buffer.from(`${clientId}:${clientSecret}`).toString('base64');
    if (req.headers.authorization !== basic) return json(res, 401, { error: 'invalid_client' });
    const token = `at-${++issued}`;
    tokens.add(token);
    return json(res, 200, { access_token: token, token_type: 'Bearer', expires_in: 1440, scope: 'read' });
  }

  const bearer = (req.headers.authorization ?? '').replace(/^Bearer /, '');
  if (!tokens.has(bearer)) return json(res, 401, { errors: [{ status: '401', title: 'Unauthorized' }] }, 'application/vnd.api+json');
  if (scenario.fail.includes(path)) return json(res, 503, { errors: [{ status: '503', title: 'Service Unavailable' }] }, 'application/vnd.api+json');
  if (scenario.slowMs) await new Promise((resolve) => setTimeout(resolve, scenario.slowMs));

  const now = Date.now();
  switch (path) {
    case '/api/v2/health':
      return json(res, 200, {
        status: 'degraded',
        timestamp: new Date(now).toISOString(),
        version: '2026.12.18',
        checks: [
          { name: 'database', status: 'ok', detail: 'connected' },
          { name: 'knx', status: 'error', detail: 'tunnel disconnected' },
          { name: 'semantic', status: 'ok', detail: 'loaded' },
        ],
      });
    case '/api/v2/stats':
      return json(res, 200, {
        timestampISO: new Date(now).toISOString(),
        counts: { events: 48210, states: 437, datapointMappings: 438, semanticResources: 876 },
        eventRange: {
          firstEventISO: new Date(now - 40 * 86_400_000).toISOString(),
          lastEventISO: new Date(now - 5 * 60_000).toISOString(),
        },
        database: { size: '128 MB' },
      });
    case '/api/v2/stats/events':
      return json(res, 200, eventStats(Number(url.searchParams.get('hours') ?? 24)));
    case '/api/v2/stats/top-active':
      return json(res, 200, { datapoints: top.slice(0, Number(url.searchParams.get('limit') ?? 20)) });
    default:
      return json(res, 404, { errors: [{ status: '404', title: 'Not Found' }] }, 'application/vnd.api+json');
  }
}

http
  .createServer((req, res) => {
    route(req, res).catch((error) => json(res, 500, { error: String(error) }));
  })
  .listen(port, '127.0.0.1');
