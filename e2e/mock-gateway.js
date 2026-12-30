// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Local test double only: a small semantic-knx-gateway with the endpoints of
// phases 4, 5 and 8 (token, health, stats, events per hour, most active
// datapoints, the datapoint list and single datapoints, devices, locations
// and functions).
// Events are dated relative to now: one burst in the first hour after local
// midnight of Europe/Vienna, so a day that is cut at UTC instead of local time
// shows on the wrong date. /test/scenario switches endpoints to errors or
// slow answers, /test/requests lists the requests per path.
// The WebSocket /messaging/ws (phase 9) follows the gateway: subprotocol, token,
// subscribe with the newly subscribed IDs as answer, updates of subscribed
// datapoints only. /test/emit sends an update, /test/ws-close closes the
// connections with a code, /test/ws tells what was received, and the scenario
// {"refuseWs": 403} refuses the upgrade.
const http = require('node:http');
const { WebSocketServer } = require('ws');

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

// Datapoints: 130 of them (three pages in the viewer), so a search has to find
// matches beyond the first page. dp-3 has no state, dp-6 was captured under
// another DPT than it is mapped to now.
const named = {
  1: { title: 'Living room light', ga: '1/1/1', dpt: '1.001', value: '1' },
  2: { title: '<b>Hostile</b> name', ga: '1/1/2', dpt: '9.001', value: '21.5' },
  3: { title: 'No state', ga: '1/1/3', dpt: '5.001', value: null },
  4: { title: 'Hall', ga: '1/1/4', dpt: '1.001', value: '0' },
  5: { title: 'Cellar', ga: '1/1/5', dpt: '16.000', value: 'Ventilation-stage-three-boost-mode-active-until-manual-reset' },
  6: { title: 'Hallway motion', ga: '1/1/6', dpt: '1.001', value: '1', capture: '1.018' },
  // Relative dimming: a JSON string with valueType "object"; the history has
  // the same string with valueType "string".
  70: { title: 'Bedroom dimming', ga: '3/0/70', dpt: '3.007', value: '{"increase":true,"stepCode":1}', valueType: 'object' },
  120: { title: 'Kitchen temperature', ga: '2/0/1', dpt: '9.001', value: '21.4' },
};

// The gateway writes the subtype as a number: "9.001" becomes knx:dpa.9.1
// (resolveDatapointTypes).
function dpaType(dpt) {
  const [main, sub = '0'] = dpt.split('.');
  return `knx:dpa.${Number(main)}.${Number(sub)}`;
}

const datapointList = Array.from({ length: 130 }, (_, index) => {
  const n = index + 1;
  const dp = named[n] ?? { title: `Datapoint ${n}`, ga: `3/${Math.floor(n / 256)}/${n % 256}`, dpt: '9.001', value: String(n % 40) };
  const attributes = { title: dp.title, readable: true, writable: n % 2 === 0, valueType: dp.valueType ?? 'string', datapointType: [dpaType(dp.dpt)] };
  if (dp.value !== null) {
    attributes.value = dp.value;
    attributes.timestamp = new Date(Date.parse('2026-12-18T07:12:44Z') + n * 60_000).toISOString();
  }
  const meta = { datapointId: `GA-${n}`, ga: dp.ga, dpt: dp.dpt, hasCurrentState: dp.value !== null };
  if (dp.capture) meta['knx:dptAtCapture'] = dp.capture;
  return { id: `dp-${n}`, type: 'datapoint', attributes, meta };
});

const apiType = 'application/vnd.api+json';

// An integer query parameter within bounds; anything else is the default, as
// on the gateway.
function intParam(url, name, fallback, lo, hi) {
  const n = Number.parseInt(url.searchParams.get(name) ?? '', 10);
  return Number.isNaN(n) ? fallback : Math.min(Math.max(n, lo), hi);
}

function datapoints(url, res) {
  const size = intParam(url, 'page[size]', 100, 1, 1000);
  const number = intParam(url, 'page[number]', 0, 0, 1_000_000);
  const data = datapointList.slice(number * size, (number + 1) * size);
  return json(res, 200, { meta: { collection: { number, size, total: datapointList.length } }, data }, apiType);
}

// Structure as the real gateway delivers it (probe of 2026-12-22, spec 4.5):
// the reference installation has 29 locations, 49 devices and 128 functions.
// The relation routes of the corrected gateway answer as it does: a single
// relation without an assignment is null, collections list full resources.
// The hierarchy of the locations is delivered by childlocations and
// parentlocation (null for the building). The datapoints of a function are
// listed with the resource ID and the datapointId as plain-string attributes.
const structureId = (prefix, n) => `${prefix}00000-${String(n).padStart(4, '0')}-4000-8000-${String(n).padStart(12, '0')}`;
const locationList = [
  { title: 'House', subtype: 'building' },
  ...['Ground floor', 'First floor', 'Basement'].map((title) => ({ title, subtype: 'floor' })),
  ...Array.from({ length: 25 }, (_, i) => ({ title: ['Living room', 'Kitchen', 'Bathroom', 'Bedroom', 'Hall'][i % 5] + (i < 5 ? '' : ` ${Math.floor(i / 5) + 1}`), subtype: 'room' })),
].map(({ title, subtype }, i) => ({
  id: structureId('10c', i + 1),
  type: 'location',
  attributes: { title, subtype },
  meta: { '@type': [`knx:${subtype}`], internalId: `house_${i + 1}`, uri: null },
}));
// two rooms of the same name on different floors
locationList[4].attributes.title = 'Pantry';
locationList[9].attributes.title = 'Pantry';
// The hierarchy: the house holds the three floors, room i (4 to 27) is on floor
// 1 + (i - 4) % 3, and the last room is a child of the one before it (depth 4).
// The relation routes childlocations and parentlocation deliver it.
const locationParent = (i) => (i === 0 ? -1 : i <= 3 ? 0 : i === 28 ? 27 : 1 + ((i - 4) % 3));
// Devices as the real gateway delivers them (physAddr, empty serialNumber), with
// some variety: Device 01 has 1.1.60, so the list by address differs from the
// list by name; Device 03 has an order and a serial number and a time; Device
// 05 has a hostile name and no manufacturer; Device 07 has no address and no
// status (it comes last); Device 08 has the standard individualAddress and the
// vendor attributes core:state and core:mediaType.
const deviceList = Array.from({ length: 49 }, (_, i) => ({
  id: structureId('d00', i + 1),
  type: 'device',
  attributes: { title: `Device ${String(i + 1).padStart(2, '0')}`, manufacturer: 'MDT', serialNumber: '', physAddr: `1.1.${i + 1}`, mediaType: 'Twisted Pair', state: 'Tested' },
  meta: { '@type': ['knx:device'], internalId: `DI-${i + 1}`, uri: `DI-${i + 1}` },
}));
deviceList[0].attributes.physAddr = '1.1.60';
Object.assign(deviceList[2].attributes, { serialNumber: '0004AB12', orderNumber: 'AKD-0424.02', lastModified: '2026-03-04T10:20:30Z' });
Object.assign(deviceList[4].attributes, { title: '<b>Hostile</b> device', manufacturer: '' });
delete deviceList[6].attributes.physAddr;
deviceList[6].attributes.state = '';
delete deviceList[7].attributes.physAddr;
delete deviceList[7].attributes.state;
delete deviceList[7].attributes.mediaType;
Object.assign(deviceList[7].attributes, { individualAddress: '2.3.4', 'core:state': 'Loaded', 'core:mediaType': 'IP' });
const functionList = Array.from({ length: 128 }, (_, i) => ({
  id: structureId('f00', i + 1),
  type: 'function',
  attributes: { title: `Function ${String(i + 1).padStart(3, '0')}` },
  meta: { '@type': ['knx:function'], internalId: `F-${100 + i}`, uri: `F-${100 + i}`, groupAddressCount: functionMembers(i).length },
}));
const structureLists = { devices: deviceList, locations: locationList, functions: functionList };

// The relations of the corrected gateway (PR #129, #119, #120, #122). Rooms are
// the locations 4 to 28. Every seventh device and every fourth function has no
// location (null, as at the gateway); every fifth datapoint has no device.
// Device 01 and Function 002 sit in the first "Pantry".
const deviceLocation = (d) => (d % 7 === 6 ? -1 : 4 + (d % 25));
const functionLocation = (f) => (f % 4 === 0 ? -1 : 4 + ((f + 24) % 25));
const datapointDevice = (k) => ((k + 1) % 5 === 0 ? -1 : k % deviceList.length);

// The datapoints of a function, as the gateway lists them: the resource ID and
// the datapointId as plain-string attributes. Function 001 has dp-1, dp-2 (a
// hostile name) and dp-999, which the datapoint collection does not have;
// Function 006 has none.
function functionMembers(i) {
  if (i === 0) return [{ id: 'dp-1', attributes: 'GA-1' }, { id: 'dp-2', attributes: 'GA-2' }, { id: 'dp-999', attributes: 'GA-999' }];
  if (i === 5) return [];
  return Array.from({ length: 2 + (i % 4) }, (_, k) => {
    const n = ((i * 3 + k) % datapointList.length) + 1;
    return { id: `dp-${n}`, attributes: `GA-${n}` };
  });
}

function structure(collection, rest, url, res) {
  const items = structureLists[collection];
  if (rest.length === 0) {
    const size = intParam(url, 'page[size]', 100, 1, 1000);
    const number = intParam(url, 'page[number]', 0, 0, 1_000_000);
    const data = items.slice(number * size, (number + 1) * size);
    return json(res, 200, { meta: { collection: { number, size, total: items.length } }, data }, apiType);
  }
  const found = items.find((item) => item.id === rest[0]);
  if (rest.length === 1 && found) return json(res, 200, { data: found }, apiType);
  if (collection === 'locations' && rest.length === 2 && rest[1] === 'childlocations' && found) {
    const at = items.indexOf(found);
    const children = items.filter((_, i) => locationParent(i) === at);
    const size = intParam(url, 'page[size]', 100, 1, 1000);
    const number = intParam(url, 'page[number]', 0, 0, 1_000_000);
    const data = children.slice(number * size, (number + 1) * size);
    return json(res, 200, { meta: { collection: { number, size, total: children.length } }, data }, apiType);
  }
  if (collection === 'locations' && rest.length === 2 && rest[1] === 'parentlocation' && found) {
    const parent = locationParent(items.indexOf(found));
    return json(res, 200, { data: parent < 0 ? null : items[parent] }, apiType);
  }
  if (collection === 'locations' && rest.length === 2 && rest[1] === 'devices' && found) {
    return page(res, url, deviceList.filter((_, d) => deviceLocation(d) === items.indexOf(found)));
  }
  if (collection === 'locations' && rest.length === 2 && rest[1] === 'functions' && found) {
    return page(res, url, functionList.filter((_, f) => functionLocation(f) === items.indexOf(found)));
  }
  if (collection === 'devices' && rest.length === 2 && rest[1] === 'location' && found) {
    const at = deviceLocation(items.indexOf(found));
    return json(res, 200, { data: at < 0 ? null : locationList[at] }, apiType);
  }
  if (collection === 'devices' && rest.length === 2 && rest[1] === 'datapoints' && found) {
    const at = items.indexOf(found);
    return page(res, url, datapointList.filter((_, k) => datapointDevice(k) === at));
  }
  if (collection === 'functions' && rest.length === 2 && found && rest[1] === 'datapoints') {
    const members = functionMembers(items.indexOf(found)).map(({ id, attributes }) => ({ id, type: 'datapoint', attributes }));
    return page(res, url, members);
  }
  if (collection === 'functions' && rest.length === 2 && found && rest[1] === 'location') {
    const at = functionLocation(items.indexOf(found));
    return json(res, 200, { data: at < 0 ? null : locationList[at] }, apiType);
  }
  return json(res, 404, { errors: [{ status: '404', title: 'Not Found' }] }, apiType);
}

// A collection answer of the given resources.
function page(res, url, list) {
  const size = intParam(url, 'page[size]', 100, 1, 1000);
  const number = intParam(url, 'page[number]', 0, 0, 1_000_000);
  const data = list.slice(number * size, (number + 1) * size);
  return json(res, 200, { meta: { collection: { number, size, total: list.length } }, data }, apiType);
}

// /datapoints/{id}/device and /functions of the corrected gateway.
function datapointRelation(key, relation, url, res) {
  const k = datapointList.findIndex((dp) => dp.id === key);
  if (k < 0) return json(res, 404, { errors: [{ status: '404', title: 'Not Found' }] }, apiType);
  if (relation === 'device') {
    const at = datapointDevice(k);
    return json(res, 200, { data: at < 0 ? null : deviceList[at] }, apiType);
  }
  return page(res, url, functionList.filter((_, f) => functionMembers(f).some((m) => m.id === key)));
}

// History events, relative to the start of the mock, so the last 24 hours of
// the viewer hold them for the whole run. dp-4 has none; dp-129 and dp-130
// have 1150, which takes two requests of 1000 (dp-130 pages, dp-129 fails on
// the second request); dp-127 has 2600; dp-128 fails as a whole; dp-6 was
// captured under another DPT. dp-120 also has events of 3, 12 and 45 days ago.
const bootedAt = Date.now();
const minute = 60_000;
const dayMs = 24 * 60 * minute;
const historyOf = {
  // past: older events in days before the start of the mock, oldest first;
  // they show in 7 days (3), in a month (12) and in neither (45).
  'dp-120': { dpt: '9.001', values: [19.5, 20.1, 21.4, 22.8, 21.9, 20.7, 20.2, 21.0, 22.3, 23.1, 22.0, 21.4], every: 90 * minute, past: [[45, 15.5], [12, 17.5], [3, 18.5]] },
  'dp-1': { dpt: '1.001', values: [true, false, true, true, false, true], every: 120 * minute },
  'dp-5': { dpt: '16.000', values: ['Stage one', 'Stage two', 'Ventilation-stage-three-boost-mode-active-until-manual-reset'], every: 200 * minute },
  // The oldest event is the raw number of a gateway that did not decode DPT 3.
  'dp-70': { dpt: '3.007', values: [9, '{"increase":false,"stepCode":3}', '{"increase":false,"stepCode":0}', '{"increase":true,"stepCode":1}'], every: 60 * minute },
  'dp-6': { dpt: '1.018', values: [true, false, true], every: 150 * minute },
  'dp-2': { dpt: '9.001', values: [20, 21.5], every: 100 * minute },
  'dp-130': { dpt: '9.001', values: Array.from({ length: 1150 }, (_, i) => 18 + ((i * 7) % 90) / 10), every: minute },
  'dp-129': { dpt: '9.001', values: Array.from({ length: 1150 }, (_, i) => 18 + ((i * 7) % 90) / 10), every: minute },
  'dp-128': { dpt: '9.001', values: [20, 22, 21], every: 60 * minute },
  // 2600 events every 3 minutes: 480 within 24 hours, all of them within 7 days.
  'dp-127': { dpt: '9.001', values: Array.from({ length: 2600 }, (_, i) => 18 + ((i * 7) % 90) / 10), every: 3 * minute },
};

function historyOfDatapoint(spec) {
  const past = (spec.past ?? []).map(([days, value]) => ({ at: bootedAt - days * dayMs, value }));
  const recent = spec.values.map((value, i, list) => ({ at: bootedAt - (list.length - i) * spec.every, value }));
  return [...past, ...recent].map((e, i) => ({ ...e, i }));
}

function historyEvents(key, url, res) {
  const found = datapointList.find((dp) => dp.id === key || dp.meta.datapointId === key || dp.meta.ga === key);
  if (!found) return json(res, 404, { errors: [{ status: '404', title: 'Not Found' }] }, apiType);
  const start = Date.parse(url.searchParams.get('start') ?? '');
  const end = Date.parse(url.searchParams.get('end') ?? '');
  const limit = Number(url.searchParams.get('limit') ?? 500);
  if (!Number.isInteger(limit)) {
    return json(res, 400, { errors: [{ status: '400', title: 'Bad Request' }] }, apiType);
  }
  if (Number.isNaN(start) || Number.isNaN(end) || start >= end || !(limit >= 1 && limit <= 1000)) {
    return json(res, 400, { errors: [{ status: '400', title: 'Bad Request' }] }, apiType);
  }
  if (scenario.failCursor && url.searchParams.get('cursor')) {
    return json(res, 503, { errors: [{ status: '503', title: 'Service Unavailable' }] }, apiType);
  }
  if (scenario.badCursorOnce && url.searchParams.get('cursor')) {
    scenario.badCursorOnce = false;
    return json(res, 400, { errors: [{ status: '400', title: 'Bad Request', detail: 'invalid cursor' }] }, apiType);
  }
  // Like the gateway, the cursor is bound to datapoint, range and limit; a
  // cursor that does not decode or belongs to another query is a 400.
  const bound = [found.id, start, end, limit].join('|');
  let offset = 0;
  let asOf = Math.min(end, Date.now());
  const cursor = url.searchParams.get('cursor');
  if (cursor) {
    let decoded;
    try {
      decoded = JSON.parse(Buffer.from(cursor, 'base64url').toString());
    } catch {
      decoded = null;
    }
    if (!decoded || decoded.bound !== bound || !Number.isInteger(decoded.offset) || decoded.offset < 0 || !Number.isFinite(decoded.asOf)) {
      return json(res, 400, { errors: [{ status: '400', title: 'Bad Request', detail: 'invalid cursor' }] }, apiType);
    }
    offset = decoded.offset;
    asOf = decoded.asOf;
  }

  const spec = historyOf[found.id];
  const all = (spec ? historyOfDatapoint(spec) : []).filter((e) => e.at >= start && e.at < asOf);
  const page = all.slice(offset, offset + limit);
  const next = offset + limit < all.length ? Buffer.from(JSON.stringify({ bound, offset: offset + limit, asOf })).toString('base64url') : null;
  const data = page.map((e) => ({
    id: `ev-${found.id}-${e.i}`,
    type: 'history-event',
    attributes: {
      timestamp: new Date(e.at).toISOString(),
      value: e.value,
      valueType: typeof e.value === 'boolean' ? 'boolean' : typeof e.value === 'number' ? 'number' : 'string',
      dptAtCapture: spec.dpt,
    },
    meta: { ga: found.meta.ga, imported: false },
  }));
  return json(res, 200, {
    meta: {
      query: { datapointId: found.id, start: new Date(start).toISOString(), end: new Date(end).toISOString(), asOf: new Date(asOf).toISOString() },
      page: { limit, returned: data.length, nextCursor: next },
    },
    data,
  });
}

const sockets = new WebSocketServer({ noServer: true, handleProtocols: (protocols) => (protocols.has('gw.knx.org') ? 'gw.knx.org' : false) });
let wsActions = [];

async function body(req) {
  const chunks = [];
  for await (const chunk of req) chunks.push(chunk);
  return JSON.parse(Buffer.concat(chunks).toString() || '{}');
}

function upgrade(req, socket, head) {
  const path = new URL(req.url, `http://127.0.0.1:${port}`).pathname;
  requests[path] = (requests[path] ?? 0) + 1;
  const refuse = (status, text) => socket.end(`HTTP/1.1 ${status} ${text}\r\nConnection: close\r\nContent-Length: 0\r\n\r\n`);
  if (path !== '/messaging/ws') return refuse(404, 'Not Found');
  if (!(req.headers['sec-websocket-protocol'] ?? '').includes('gw.knx.org')) return refuse(400, 'Bad Request');
  if (!tokens.has((req.headers.authorization ?? '').replace(/^Bearer /, ''))) return refuse(401, 'Unauthorized');
  if (scenario.refuseWs) return refuse(scenario.refuseWs, 'Refused');
  sockets.handleUpgrade(req, socket, head, (client) => {
    client.subscribed = new Set();
    client.send(JSON.stringify({ type: 'welcome', data: { protocol: 'gw.knx.org', path, scope: 'read' } }));
    client.on('message', (data) => {
      const { action, items = [] } = JSON.parse(data.toString());
      wsActions.push(action);
      if (action !== 'subscribe') return client.send(JSON.stringify({ type: 'error', errors: [{ status: '403', title: 'Forbidden' }] }));
      const added = items.filter(({ id }) => datapointList.some((dp) => dp.id === id) && !client.subscribed.has(id));
      for (const { id } of added) client.subscribed.add(id);
      client.send(JSON.stringify({ type: 'subscribed', data: added }));
    });
  });
}

// Sends an update of a datapoint; count repeats it, dpt and value override the
// mapped ones, unknown sends it for an ID that nobody knows.
function emit({ id, value = '1', dpt, count = 1, unknown = false }) {
  const dp = datapointList.find((d) => d.id === id);
  let reached = 0;
  for (const client of sockets.clients) {
    if (!unknown && !client.subscribed.has(id)) continue;
    reached++;
    for (let i = 0; i < count; i++) {
      client.send(JSON.stringify({
        type: 'update',
        data: [{
          id,
          type: 'datapoint',
          attributes: { value, valueType: dp?.attributes.valueType ?? 'string', timestamp: new Date().toISOString() },
          meta: { datapointId: dp?.meta.datapointId ?? 'GA-X', ga: dp?.meta.ga ?? '9/9/9', dpt: dpt ?? dp?.meta.dpt ?? '1.001' },
        }],
      }));
    }
  }
  return reached;
}

async function route(req, res) {
  const url = new URL(req.url, `http://127.0.0.1:${port}`);
  const path = url.pathname;

  if (path === '/test/health') return json(res, 200, { ok: true });
  if (path === '/test/requests') return json(res, 200, requests);
  if (path === '/test/reset') {
    scenario = { fail: [], slowMs: 0 };
    requests = {};
    wsActions = [];
    return json(res, 200, scenario);
  }
  if (path === '/test/scenario' && req.method === 'POST') {
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    scenario = { fail: [], slowMs: 0, ...JSON.parse(Buffer.concat(chunks).toString() || '{}') };
    return json(res, 200, scenario);
  }

  if (path === '/test/emit' && req.method === 'POST') return json(res, 200, { reached: emit(await body(req)) });
  if (path === '/test/ws-close' && req.method === 'POST') {
    const { code } = await body(req);
    for (const client of sockets.clients) client.close(code, 'test');
    return json(res, 200, { ok: true });
  }
  if (path === '/test/ws') {
    const clients = [...sockets.clients].filter((c) => c.readyState === c.OPEN);
    return json(res, 200, { clients: clients.length, subscriptions: clients.reduce((n, c) => n + c.subscribed.size, 0), actions: wsActions });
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
    default: {
      if (path === '/api/v2/datapoints') return datapoints(url, res);
      const parts = path.match(/^\/api\/v2\/(devices|locations|functions)((?:\/[^/]+)*)$/);
      if (parts) return structure(parts[1], parts[2].split('/').slice(1).map(decodeURIComponent), url, res);
      const relation = path.match(/^\/api\/v2\/datapoints\/([^/]+)\/(device|functions)$/);
      if (relation) return datapointRelation(decodeURIComponent(relation[1]), relation[2], url, res);
      const events = path.match(/^\/api\/v2\/datapoints\/([^/]+)\/history-events$/);
      if (events) return historyEvents(decodeURIComponent(events[1]), url, res);
      // Like the gateway, also by datapointId or group address.
      const key = path.startsWith('/api/v2/datapoints/') && decodeURIComponent(path.slice(19));
      const found = key && datapointList.find((dp) => dp.id === key || dp.meta.datapointId === key || dp.meta.ga === key);
      if (found) return json(res, 200, { data: found }, apiType);
      return json(res, 404, { errors: [{ status: '404', title: 'Not Found' }] }, apiType);
    }
  }
}

http
  .createServer((req, res) => {
    route(req, res).catch((error) => json(res, 500, { error: String(error) }));
  })
  .on('upgrade', upgrade)
  .listen(port, '127.0.0.1');
