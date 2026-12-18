// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Minimal reverse proxy like a Nginx Proxy Manager custom location "/knx"
// without forward path: requests to /knx and below /knx/ go to the viewer on
// 4185 with the path unchanged, everything else is answered by the proxy
// itself (the "other application" on the same host). Responses are streamed.
//
// The proxy sends misleading X-Forwarded-* headers: the viewer must build its
// URLs from BASE_PATH only.
const http = require('node:http');

const listen = { host: '127.0.0.1', port: 4186 };
const upstream = { host: '127.0.0.1', port: 4185 };
const prefix = '/knx/';

const server = http.createServer((req, res) => {
  const requestPath = req.url.split('?', 1)[0];
  if (requestPath !== '/knx' && !requestPath.startsWith(prefix)) {
    res.writeHead(404, { 'content-type': 'text/plain', 'x-served-by': 'base-path-proxy' });
    return res.end('Not the viewer: outside /knx/');
  }
  const forwarded = http.request(
    {
      ...upstream,
      method: req.method,
      path: req.url,
      headers: {
        ...req.headers,
        'x-forwarded-host': 'wrong.example.org',
        'x-forwarded-proto': 'https',
        'x-forwarded-prefix': '/wrong',
        'x-forwarded-for': req.socket.remoteAddress,
      },
    },
    (upstreamRes) => {
      res.writeHead(upstreamRes.statusCode, upstreamRes.headers);
      upstreamRes.pipe(res);
    },
  );
  forwarded.on('error', (error) => {
    if (!res.headersSent) {
      res.writeHead(502, { 'content-type': 'text/plain' });
      res.end(`Bad gateway: ${error.message}`);
    } else {
      res.destroy(error);
    }
  });
  res.on('close', () => forwarded.destroy());
  req.pipe(forwarded);
});

server.listen(listen.port, listen.host, () =>
  console.log(`Base path proxy on ${listen.host}:${listen.port}${prefix} -> ${upstream.port}`),
);
