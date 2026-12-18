// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Local test double only: it is not a Keycloak implementation. It signs ID
// and access tokens (RS256) with Keycloak's claims, shows a minimal login
// form and records logouts. /test/logouts lists them, DELETE clears the list.
const http = require('node:http');
const crypto = require('node:crypto');
const nodeUrl = require('node:url');

const port = 4184;
const origin = `http://127.0.0.1:${port}`;
const issuer = `${origin}/realms/test`;
const clientId = 'semantic-knx-viewer';
const clientSecret = 'e2e-secret';
// Registered redirect URIs and the matching post-logout URIs: the viewers
// with sign-in (playwright.config.js, ports 4187 and 4190).
const clients = {
  'http://127.0.0.1:4187/auth/callback': 'http://127.0.0.1:4187/',
  'http://127.0.0.1:4190/auth/callback': 'http://127.0.0.1:4190/',
};
const postLogoutURIs = Object.values(clients);
// alice has the client role, bob is a valid user without it.
const users = { alice: ['knx-viewer'], bob: ['other-role'] };
const { privateKey, publicKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 2048 });
const jwk = { ...publicKey.export({ format: 'jwk' }), kid: 'e2e-key', use: 'sig', alg: 'RS256' };
const codes = new Map();
let logouts = [];

function json(res, status, value) {
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(JSON.stringify(value));
}

function redirect(res, location) {
  res.writeHead(303, { location });
  res.end();
}

function sign(claims) {
  const encode = (value) => Buffer.from(JSON.stringify(value)).toString('base64url');
  const content = `${encode({ alg: 'RS256', kid: 'e2e-key', typ: 'JWT' })}.${encode(claims)}`;
  return `${content}.${crypto.sign('RSA-SHA256', Buffer.from(content), privateKey).toString('base64url')}`;
}

async function form(req) {
  const chunks = [];
  for await (const chunk of req) chunks.push(chunk);
  return new URLSearchParams(Buffer.concat(chunks).toString());
}

function authorizedClient(req, params) {
  const basic = 'Basic ' + Buffer.from(`${clientId}:${clientSecret}`).toString('base64');
  return (
    req.headers.authorization === basic ||
    (params.get('client_id') === clientId && params.get('client_secret') === clientSecret)
  );
}

function validAuthRequest(q) {
  return (
    q.get('client_id') === clientId &&
    Object.hasOwn(clients, q.get('redirect_uri')) &&
    q.get('response_type') === 'code' &&
    q.get('code_challenge_method') === 'S256' &&
    q.get('state') &&
    q.get('nonce') &&
    q.get('code_challenge')
  );
}

const server = http.createServer(async (req, res) => {
  try {
    const url = new nodeUrl.URL(req.url, origin);
    const p = url.pathname;
    if (p === '/test/health') return json(res, 200, { ok: true });
    if (p === '/test/logouts' && req.method === 'GET') return json(res, 200, logouts);
    if (p === '/test/logouts' && req.method === 'DELETE') {
      logouts = [];
      return json(res, 200, {});
    }
    if (p === '/realms/test/.well-known/openid-configuration') {
      return json(res, 200, {
        issuer,
        authorization_endpoint: `${issuer}/protocol/openid-connect/auth`,
        token_endpoint: `${issuer}/protocol/openid-connect/token`,
        jwks_uri: `${issuer}/protocol/openid-connect/certs`,
        end_session_endpoint: `${issuer}/protocol/openid-connect/logout`,
        response_types_supported: ['code'],
        subject_types_supported: ['public'],
        id_token_signing_alg_values_supported: ['RS256'],
      });
    }
    if (p === '/realms/test/protocol/openid-connect/certs') return json(res, 200, { keys: [jwk] });
    if (p === '/realms/test/protocol/openid-connect/auth' && req.method === 'GET') {
      if (!validAuthRequest(url.searchParams))
        return json(res, 400, { error: 'invalid_authorization_request' });
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' });
      return res.end(`<!doctype html><title>Test Keycloak</title><h1>Test Keycloak</h1>
        <form method="post"><label>Username <input name="username" required></label>
        <label>Password <input name="password" type="password" required></label>
        <button type="submit">Sign in</button></form>`);
    }
    if (p === '/realms/test/protocol/openid-connect/auth' && req.method === 'POST') {
      const q = url.searchParams;
      const params = await form(req);
      const username = params.get('username');
      if (!users[username] || params.get('password') !== 'test-password' || !validAuthRequest(q)) {
        return json(res, 400, { error: 'invalid_login' });
      }
      const code = crypto.randomBytes(24).toString('base64url');
      codes.set(code, {
        username,
        nonce: q.get('nonce'),
        challenge: q.get('code_challenge'),
        redirectUri: q.get('redirect_uri'),
      });
      const dest = new nodeUrl.URL(q.get('redirect_uri'));
      dest.searchParams.set('state', q.get('state'));
      dest.searchParams.set('code', code);
      return redirect(res, dest.toString());
    }
    if (p === '/realms/test/protocol/openid-connect/token' && req.method === 'POST') {
      const params = await form(req);
      if (!authorizedClient(req, params)) return json(res, 401, { error: 'invalid_client' });
      const code = codes.get(params.get('code'));
      codes.delete(params.get('code'));
      const challenge = crypto
        .createHash('sha256')
        .update(params.get('code_verifier') || '')
        .digest('base64url');
      if (
        params.get('grant_type') !== 'authorization_code' ||
        !code ||
        code.challenge !== challenge ||
        params.get('redirect_uri') !== code.redirectUri
      ) {
        return json(res, 400, { error: 'invalid_grant' });
      }
      const now = Math.floor(Date.now() / 1000);
      const base = {
        iss: issuer,
        sub: `${code.username}-id`,
        iat: now,
        exp: now + 300,
        preferred_username: code.username,
      };
      return json(res, 200, {
        token_type: 'Bearer',
        expires_in: 300,
        id_token: sign({ ...base, aud: clientId, azp: clientId, nonce: code.nonce }),
        access_token: sign({
          ...base,
          aud: 'account',
          azp: clientId,
          typ: 'Bearer',
          resource_access: {
            [clientId]: { roles: users[code.username] },
            account: { roles: ['view-profile'] },
          },
        }),
      });
    }
    if (p === '/realms/test/protocol/openid-connect/logout') {
      // Like Keycloak: post_logout_redirect_uri needs id_token_hint or client_id.
      const postLogout = url.searchParams.get('post_logout_redirect_uri');
      if (!postLogoutURIs.includes(postLogout) || url.searchParams.get('client_id') !== clientId)
        return json(res, 400, { error: 'invalid_logout' });
      logouts.push({ idTokenHint: Boolean(url.searchParams.get('id_token_hint')) });
      return redirect(res, postLogout);
    }
    json(res, 404, { error: 'not_found' });
  } catch (error) {
    console.error(error);
    if (!res.headersSent) json(res, 500, { error: 'mock_failure' });
    else res.destroy(error);
  }
});

server.listen(port, '127.0.0.1', () => console.log(`Keycloak test double on 127.0.0.1:${port}`));
