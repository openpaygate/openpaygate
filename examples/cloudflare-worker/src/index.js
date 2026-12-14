/**
 * OpenPayGate Webhook & EasyPay Callback Demo for Cloudflare Workers
 *
 * Zero runtime dependencies (pure Web Crypto API + pure-JS UTF-8 MD5).
 * Supports:
 *   - POST /webhook (or POST /)         : Standard OpenPayGate HMAC-SHA256 webhook
 *   - GET  /easypay/notify              : EasyPay MD5 callback (returns plain "success")
 *   - GET  /return                      : Hosted checkout redirect_url / EasyPay return_url
 *   - GET  /events & DELETE /events     : JSON inspector API (protected if INSPECT_TOKEN is set)
 *   - GET  /                            : Live Webhook Inspector HTML UI
 *   - GET  /healthz                     : Health & configuration status
 */

const encoder = new TextEncoder();
const MAX_EVENTS = 50;
const KV_EVENTS_KEY = 'recent_events';
const KV_TTL_SECONDS = 7 * 24 * 60 * 60; // 7 days

// Isolate-local fallback storage when KV binding (WEBHOOK_EVENTS) is not configured.
const memoryEvents = [];
const memorySeenIds = new Set();

export function hexToBytes(hex) {
  if (typeof hex !== 'string') return null;
  const clean = hex.trim();
  if (clean.length === 0 || clean.length % 2 !== 0 || !/^[0-9a-fA-F]+$/.test(clean)) {
    return null;
  }
  const out = new Uint8Array(clean.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = parseInt(clean.slice(i * 2, i * 2 + 2), 16);
  }
  return out;
}

export function bytesToHex(bytes) {
  let hex = '';
  for (let i = 0; i < bytes.length; i++) {
    hex += bytes[i].toString(16).padStart(2, '0');
  }
  return hex;
}

export function timingSafeEqualBytes(a, b) {
  if (!(a instanceof Uint8Array) || !(b instanceof Uint8Array) || a.length !== b.length) {
    return false;
  }
  let diff = 0;
  for (let i = 0; i < a.length; i++) {
    diff |= a[i] ^ b[i];
  }
  return diff === 0;
}

export function timingSafeEqualString(a, b) {
  if (typeof a !== 'string' || typeof b !== 'string') return false;
  return timingSafeEqualBytes(encoder.encode(a), encoder.encode(b));
}

/**
 * Compute OpenPayGate standard webhook signature:
 *   lowercase hex HMAC-SHA256(webhookSecret, `${timestamp}.${rawBody}`)
 */
export async function computeWebhookSignature(secret, timestamp, rawBody) {
  const key = await crypto.subtle.importKey(
    'raw',
    encoder.encode(secret),
    { name: 'HMAC', hash: 'SHA-256' },
    false,
    ['sign'],
  );
  const sigBuf = await crypto.subtle.sign('HMAC', key, encoder.encode(`${timestamp}.${rawBody}`));
  return bytesToHex(new Uint8Array(sigBuf));
}

/**
 * Verify OpenPayGate X-Webhook-Signature in constant time via Web Crypto.
 */
export async function verifyWebhookSignature(secret, timestamp, rawBody, signatureHeader) {
  const sigBytes = hexToBytes(signatureHeader);
  if (!sigBytes || sigBytes.length !== 32) return false;
  const key = await crypto.subtle.importKey(
    'raw',
    encoder.encode(secret),
    { name: 'HMAC', hash: 'SHA-256' },
    false,
    ['verify'],
  );
  return crypto.subtle.verify('HMAC', key, sigBytes, encoder.encode(`${timestamp}.${rawBody}`));
}

/**
 * Pure-JS RFC 1321 MD5 over UTF-8 bytes (matches Go crypto/md5 byte-for-byte).
 * Keeps the Worker 100% portable across Cloudflare Workers & Node.js tests.
 */
const MD5_S = [
  7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22,
  5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20,
  4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23,
  6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21,
];

const MD5_K = new Uint32Array(64);
for (let i = 0; i < 64; i++) {
  MD5_K[i] = Math.floor(Math.abs(Math.sin(i + 1)) * 0x100000000) >>> 0;
}

export function md5Hex(input) {
  const bytes = input instanceof Uint8Array ? input : encoder.encode(String(input));
  const origLen = bytes.length;
  const bitLen = origLen * 8;
  const paddedLen = ((origLen + 8) >> 6) * 64 + 64;
  const buf = new Uint8Array(paddedLen);
  buf.set(bytes);
  buf[origLen] = 0x80;

  const view = new DataView(buf.buffer);
  view.setUint32(paddedLen - 8, bitLen >>> 0, true);
  view.setUint32(paddedLen - 4, Math.floor(bitLen / 0x100000000) >>> 0, true);

  let a0 = 0x67452301;
  let b0 = 0xefcdab89;
  let c0 = 0x98badcfe;
  let d0 = 0x10325476;

  const M = new Uint32Array(16);
  for (let offset = 0; offset < paddedLen; offset += 64) {
    for (let j = 0; j < 16; j++) {
      M[j] = view.getUint32(offset + j * 4, true);
    }
    let A = a0;
    let B = b0;
    let C = c0;
    let D = d0;

    for (let i = 0; i < 64; i++) {
      let F;
      let g;
      if (i < 16) {
        F = (B & C) | (~B & D);
        g = i;
      } else if (i < 32) {
        F = (D & B) | (~D & C);
        g = (5 * i + 1) & 15;
      } else if (i < 48) {
        F = B ^ C ^ D;
        g = (3 * i + 5) & 15;
      } else {
        F = C ^ (B | ~D);
        g = (7 * i) & 15;
      }
      const temp = D;
      D = C;
      C = B;
      const sum = (A + F + MD5_K[i] + M[g]) >>> 0;
      const rot = ((sum << MD5_S[i]) | (sum >>> (32 - MD5_S[i]))) >>> 0;
      B = (B + rot) >>> 0;
      A = temp;
    }

    a0 = (a0 + A) >>> 0;
    b0 = (b0 + B) >>> 0;
    c0 = (c0 + C) >>> 0;
    d0 = (d0 + D) >>> 0;
  }

  const out = new Uint8Array(16);
  const outView = new DataView(out.buffer);
  outView.setUint32(0, a0, true);
  outView.setUint32(4, b0, true);
  outView.setUint32(8, c0, true);
  outView.setUint32(12, d0, true);
  return bytesToHex(out);
}

/**
 * Compute canonical EasyPay MD5 signature matching OpenPayGate's security.ComputeEasyPayMD5.
 */
export function computeEasyPayMD5(searchParams, secret) {
  const uniqueFirst = new Map();
  for (const [k, v] of searchParams.entries()) {
    if (!uniqueFirst.has(k)) {
      uniqueFirst.set(k, v);
    }
  }
  const keys = [];
  for (const [k, v] of uniqueFirst.entries()) {
    if (k === 'sign' || k === 'sign_type' || v === '') continue;
    keys.push(k);
  }
  // Exact code-point / ASCII order matching Go sort.Strings
  keys.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));

  const canonical = keys.map((k) => `${k}=${uniqueFirst.get(k)}`).join('&') + secret;
  return md5Hex(canonical);
}

export function verifyEasyPaySignature(searchParams, secret) {
  const provided = hexToBytes(searchParams.get('sign') || '');
  if (!provided || provided.length !== 16) return false;
  const expected = hexToBytes(computeEasyPayMD5(searchParams, secret));
  if (!expected) return false;
  return timingSafeEqualBytes(expected, provided);
}

function isTruthy(val) {
  return String(val || '').trim().toLowerCase() === 'true';
}

function parseMaxSkewSec(env) {
  if (env.MAX_TIMESTAMP_SKEW_SEC === undefined || env.MAX_TIMESTAMP_SKEW_SEC === '') {
    return 300;
  }
  const parsed = Number(env.MAX_TIMESTAMP_SKEW_SEC);
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : 300;
}

function parseForcedStatus(url, env) {
  if (!isTruthy(env.ENABLE_TEST_FAULTS)) return null;
  const raw = url.searchParams.get('force_status');
  if (!raw) return null;
  const code = Number(raw);
  if (Number.isInteger(code) && code >= 400 && code <= 599) {
    return code;
  }
  return null;
}

async function checkAndMarkSeen(env, dedupKey) {
  if (!dedupKey) return false;
  if (env.WEBHOOK_EVENTS) {
    const kvKey = `seen:${dedupKey}`;
    const existing = await env.WEBHOOK_EVENTS.get(kvKey);
    if (existing !== null) return true;
    await env.WEBHOOK_EVENTS.put(kvKey, new Date().toISOString(), {
      expirationTtl: KV_TTL_SECONDS,
    });
    return false;
  }
  if (memorySeenIds.has(dedupKey)) return true;
  if (memorySeenIds.size >= 500) {
    const oldest = memorySeenIds.values().next().value;
    memorySeenIds.delete(oldest);
  }
  memorySeenIds.add(dedupKey);
  return false;
}

async function appendEvent(env, record) {
  if (env.WEBHOOK_EVENTS) {
    let list = [];
    try {
      const raw = await env.WEBHOOK_EVENTS.get(KV_EVENTS_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) list = parsed;
      }
    } catch {
      list = [];
    }
    list.unshift(record);
    if (list.length > MAX_EVENTS) list.length = MAX_EVENTS;
    await env.WEBHOOK_EVENTS.put(KV_EVENTS_KEY, JSON.stringify(list), {
      expirationTtl: KV_TTL_SECONDS,
    });
    return;
  }
  memoryEvents.unshift(record);
  if (memoryEvents.length > MAX_EVENTS) memoryEvents.length = MAX_EVENTS;
}

async function listEvents(env) {
  if (env.WEBHOOK_EVENTS) {
    try {
      const raw = await env.WEBHOOK_EVENTS.get(KV_EVENTS_KEY);
      if (!raw) return [];
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? parsed : [];
    } catch {
      return [];
    }
  }
  return [...memoryEvents];
}

async function clearEvents(env) {
  if (env.WEBHOOK_EVENTS) {
    await env.WEBHOOK_EVENTS.delete(KV_EVENTS_KEY);
    return;
  }
  memoryEvents.length = 0;
  memorySeenIds.clear();
}

function isInspectAuthorized(request, url, env) {
  const token = (env.INSPECT_TOKEN || '').trim();
  if (!token) return true;
  const auth = request.headers.get('Authorization') || '';
  if (auth.startsWith('Bearer ')) {
    if (timingSafeEqualString(auth.slice(7).trim(), token)) return true;
  }
  const queryToken = url.searchParams.get('token') || '';
  if (queryToken && timingSafeEqualString(queryToken, token)) return true;
  return false;
}

function jsonResponse(data, status = 200) {
  return new Response(JSON.stringify(data, null, 2), {
    status,
    headers: {
      'Content-Type': 'application/json; charset=utf-8',
      'Cache-Control': 'no-store',
    },
  });
}

function escapeHtml(str) {
  return String(str ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

async function handleStandardWebhook(request, url, env) {
  const receivedAt = new Date().toISOString();
  const rawBody = await request.text();
  const webhookId = request.headers.get('X-Webhook-Id') || '';
  const timestamp = request.headers.get('X-Webhook-Timestamp') || '';
  const signature = request.headers.get('X-Webhook-Signature') || '';

  let parsed = null;
  try {
    parsed = rawBody ? JSON.parse(rawBody) : null;
  } catch {
    parsed = null;
  }

  const secret = (env.WEBHOOK_SECRET || '').trim();
  const allowUnverified = isTruthy(env.ALLOW_UNVERIFIED);
  const maxSkewSec = parseMaxSkewSec(env);

  let verified = false;
  let error = '';
  let httpStatus = 200;

  if (!secret) {
    if (!allowUnverified) {
      httpStatus = 500;
      error = 'WEBHOOK_SECRET is not configured (set via `wrangler secret put WEBHOOK_SECRET` or set ALLOW_UNVERIFIED=true for smoke tests)';
    } else {
      error = 'unverified: WEBHOOK_SECRET not configured (ALLOW_UNVERIFIED=true)';
    }
  } else if (!timestamp || !signature) {
    httpStatus = 401;
    error = 'missing X-Webhook-Timestamp or X-Webhook-Signature header';
  } else {
    const tsNum = Number(timestamp);
    const nowSec = Math.floor(Date.now() / 1000);
    if (!Number.isInteger(tsNum)) {
      httpStatus = 401;
      error = 'invalid X-Webhook-Timestamp';
    } else if (maxSkewSec > 0 && Math.abs(nowSec - tsNum) > maxSkewSec) {
      httpStatus = 401;
      error = `timestamp skew exceeded (${Math.abs(nowSec - tsNum)}s > ${maxSkewSec}s)`;
    } else {
      verified = await verifyWebhookSignature(secret, timestamp, rawBody, signature);
      if (!verified) {
        httpStatus = 401;
        error = 'invalid HMAC-SHA256 signature';
      }
    }
  }

  let duplicate = false;
  if (httpStatus === 200) {
    const forced = parseForcedStatus(url, env);
    if (forced !== null) {
      httpStatus = forced;
      error = `simulated HTTP ${forced} via force_status`;
    } else if (webhookId) {
      duplicate = await checkAndMarkSeen(env, `hmac:${webhookId}`);
    }
  }

  const orderData = parsed && typeof parsed.data === 'object' && parsed.data !== null ? parsed.data : {};
  const record = {
    id: `rec_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`,
    protocol: 'hmac_sha256',
    method: request.method,
    path: url.pathname,
    received_at: receivedAt,
    http_status: httpStatus,
    verified,
    duplicate,
    error,
    webhook_id: webhookId,
    timestamp,
    signature,
    event: parsed?.event || 'unknown',
    order_id: orderData.order_id || '',
    merchant_order_id: orderData.merchant_order_id || '',
    status: orderData.status || '',
    chain: orderData.chain || '',
    asset: orderData.asset || '',
    expected_amount: orderData.expected_amount || '',
    paid_amount: orderData.paid_amount || '',
    tx_hash: orderData.tx_hash || '',
    headers: {
      'content-type': request.headers.get('Content-Type') || '',
      'x-webhook-id': webhookId,
      'x-webhook-timestamp': timestamp,
      'x-webhook-signature': signature,
      'user-agent': request.headers.get('User-Agent') || '',
    },
    payload: parsed ?? rawBody,
  };

  await appendEvent(env, record);

  const logEntry = {
    tag: 'openpaygate_webhook',
    protocol: record.protocol,
    http_status: httpStatus,
    verified,
    duplicate,
    error: error || undefined,
    webhook_id: webhookId,
    event: record.event,
    order_id: record.order_id,
    merchant_order_id: record.merchant_order_id,
    chain: record.chain,
    asset: record.asset,
    paid_amount: record.paid_amount,
    tx_hash: record.tx_hash,
  };
  if (httpStatus >= 400) {
    console.warn(JSON.stringify(logEntry));
    return jsonResponse({ ok: false, verified, error, webhook_id: webhookId }, httpStatus);
  }

  console.log(JSON.stringify(logEntry));

  // TODO: Replace this with your real business fulfillment logic (idempotent on order_id / webhook_id).
  return jsonResponse({
    ok: true,
    verified,
    duplicate,
    webhook_id: webhookId,
    event: record.event,
    order_id: record.order_id,
    merchant_order_id: record.merchant_order_id,
    status: record.status,
  }, 200);
}

async function handleEasyPayCallback(request, url, env) {
  const receivedAt = new Date().toISOString();
  const q = url.searchParams;
  const secret = (env.EASYPAY_SECRET || '').trim();
  const allowUnverified = isTruthy(env.ALLOW_UNVERIFIED);

  const paramsObj = {};
  for (const [k, v] of q.entries()) {
    paramsObj[k] = v;
  }

  let verified = false;
  let error = '';
  let httpStatus = 200;

  if (!secret) {
    if (!allowUnverified) {
      httpStatus = 500;
      error = 'EASYPAY_SECRET is not configured (set via `wrangler secret put EASYPAY_SECRET` or set ALLOW_UNVERIFIED=true)';
    } else {
      error = 'unverified: EASYPAY_SECRET not configured (ALLOW_UNVERIFIED=true)';
    }
  } else if (!q.get('sign')) {
    httpStatus = 401;
    error = 'missing sign query parameter';
  } else {
    verified = verifyEasyPaySignature(q, secret);
    if (!verified) {
      httpStatus = 401;
      error = 'invalid EasyPay MD5 signature';
    }
  }

  let duplicate = false;
  const tradeNo = q.get('trade_no') || '';
  if (httpStatus === 200) {
    const forced = parseForcedStatus(url, env);
    if (forced !== null) {
      httpStatus = forced;
      error = `simulated HTTP ${forced} via force_status`;
    } else if (tradeNo) {
      duplicate = await checkAndMarkSeen(env, `easypay:${tradeNo}`);
    }
  }

  const record = {
    id: `rec_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`,
    protocol: 'easypay_md5',
    method: request.method,
    path: url.pathname,
    received_at: receivedAt,
    http_status: httpStatus,
    verified,
    duplicate,
    error,
    webhook_id: tradeNo,
    timestamp: receivedAt,
    signature: q.get('sign') || '',
    event: `easypay.${q.get('trade_status') || 'UNKNOWN'}`,
    order_id: tradeNo,
    merchant_order_id: q.get('out_trade_no') || '',
    status: q.get('trade_status') || '',
    chain: '',
    asset: q.get('type') || '',
    expected_amount: q.get('money') || '',
    paid_amount: q.get('money') || '',
    tx_hash: '',
    headers: {
      'user-agent': request.headers.get('User-Agent') || '',
    },
    payload: paramsObj,
  };

  await appendEvent(env, record);

  const logEntry = {
    tag: 'openpaygate_easypay',
    protocol: record.protocol,
    http_status: httpStatus,
    verified,
    duplicate,
    error: error || undefined,
    trade_no: tradeNo,
    out_trade_no: record.merchant_order_id,
    money: record.paid_amount,
    trade_status: record.status,
  };

  if (httpStatus >= 400) {
    console.warn(JSON.stringify(logEntry));
    return new Response(error || 'fail', {
      status: httpStatus,
      headers: { 'Content-Type': 'text/plain; charset=utf-8', 'Cache-Control': 'no-store' },
    });
  }

  console.log(JSON.stringify(logEntry));
  // OpenPayGate EasyPay dispatcher requires HTTP 2xx with plain body "success" or "ok".
  return new Response('success', {
    status: 200,
    headers: { 'Content-Type': 'text/plain; charset=utf-8', 'Cache-Control': 'no-store' },
  });
}

function handleReturnPage(url, env) {
  const q = url.searchParams;
  const rows = [];
  for (const [k, v] of q.entries()) {
    rows.push(`<tr><th>${escapeHtml(k)}</th><td><code>${escapeHtml(v)}</code></td></tr>`);
  }
  const hasEasyPaySign = Boolean(q.get('sign') && q.get('trade_no'));
  let sigBanner = '';
  if (hasEasyPaySign) {
    const secret = (env.EASYPAY_SECRET || '').trim();
    if (secret) {
      const ok = verifyEasyPaySignature(q, secret);
      sigBanner = ok
        ? '<p class="badge ok">EasyPay Return MD5 Signature Verified</p>'
        : '<p class="badge err">EasyPay Return MD5 Signature INVALID</p>';
    } else {
      sigBanner = '<p class="badge warn">EasyPay params detected (EASYPAY_SECRET not configured)</p>';
    }
  }

  const html = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>Payment Return — OpenPayGate Demo</title>
  <style>
    body { font-family: system-ui, -apple-system, sans-serif; background: #0b1020; color: #e5e7eb; margin: 0; padding: 32px 16px; }
    .card { max-width: 680px; margin: 0 auto; background: #131a2e; border: 1px solid #26314f; border-radius: 14px; padding: 24px; }
    h1 { margin: 0 0 8px; font-size: 22px; }
    p { color: #9ca3af; margin: 0 0 16px; }
    .badge { display: inline-block; padding: 6px 12px; border-radius: 999px; font-size: 13px; font-weight: 600; margin-bottom: 16px; }
    .badge.ok { background: #064e3b; color: #6ee7b7; }
    .badge.err { background: #7f1d1d; color: #fca5a5; }
    .badge.warn { background: #78350f; color: #fcd34d; }
    table { width: 100%; border-collapse: collapse; margin-top: 12px; font-size: 14px; }
    th, td { text-align: left; padding: 8px 10px; border-bottom: 1px solid #232d48; word-break: break-all; }
    th { color: #93c5fd; width: 34%; }
    a { color: #60a5fa; text-decoration: none; }
  </style>
</head>
<body>
  <div class="card">
    <h1>Returned from OpenPayGate Checkout</h1>
    <p>This demo <code>/return</code> endpoint simulates your merchant thank-you page. Always rely on the server-to-server Webhook (not browser return) for order fulfillment.</p>
    ${sigBanner}
    ${rows.length ? `<table>${rows.join('')}</table>` : '<p>No query parameters passed.</p>'}
    <p style="margin-top:20px"><a href="/">Open Webhook Inspector &rarr;</a></p>
  </div>
</body>
</html>`;

  return new Response(html, {
    status: 200,
    headers: { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' },
  });
}

function renderInspectorHTML(url, env, needsAuth) {
  const origin = url.origin;
  const hasKV = Boolean(env.WEBHOOK_EVENTS);
  const hasWebhookSecret = Boolean((env.WEBHOOK_SECRET || '').trim());
  const hasEasyPaySecret = Boolean((env.EASYPAY_SECRET || '').trim());
  const hasInspectToken = Boolean((env.INSPECT_TOKEN || '').trim());
  const allowUnverified = isTruthy(env.ALLOW_UNVERIFIED);

  const html = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>OpenPayGate Callback Inspector (Cloudflare Workers)</title>
  <style>
    :root { color-scheme: dark; }
    * { box-sizing: border-box; }
    body { font-family: system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; background: #0b1020; color: #e5e7eb; margin: 0; padding: 24px 16px 48px; }
    .wrap { max-width: 980px; margin: 0 auto; }
    .header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 18px; }
    h1 { margin: 0; font-size: 22px; }
    .sub { color: #9ca3af; font-size: 13px; margin-top: 4px; }
    .pills { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 16px; }
    .pill { font-size: 12px; padding: 4px 10px; border-radius: 999px; border: 1px solid #2b385c; background: #131a2e; color: #cbd5e1; }
    .pill.ok { border-color: #065f46; background: #052e23; color: #6ee7b7; }
    .pill.warn { border-color: #92400e; background: #3b2307; color: #fcd34d; }
    .pill.err { border-color: #991b1b; background: #3b0d0d; color: #fca5a5; }
    .card { background: #131a2e; border: 1px solid #253050; border-radius: 12px; padding: 16px; margin-bottom: 16px; }
    .endpoints { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 10px; }
    .ep { background: #0d1324; border: 1px solid #1f2945; border-radius: 8px; padding: 10px 12px; }
    .ep-label { font-size: 11px; text-transform: uppercase; letter-spacing: .04em; color: #93c5fd; margin-bottom: 4px; }
    .ep-url { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; word-break: break-all; color: #f3f4f6; }
    .toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-bottom: 12px; }
    button { background: #1d4ed8; color: #fff; border: 0; border-radius: 8px; padding: 7px 12px; font-size: 13px; cursor: pointer; font-weight: 500; }
    button:hover { background: #2563eb; }
    button.sec { background: #1f2937; border: 1px solid #374151; }
    button.sec:hover { background: #374151; }
    button.danger { background: #7f1d1d; }
    button.danger:hover { background: #991b1b; }
    label.chk { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: #cbd5e1; margin-left: auto; }
    .event { background: #131a2e; border: 1px solid #253050; border-radius: 12px; padding: 14px 16px; margin-bottom: 12px; }
    .ev-top { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-bottom: 8px; }
    .ev-meta { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 8px; font-size: 12px; color: #cbd5e1; margin-bottom: 8px; }
    .ev-meta span { color: #9ca3af; }
    .ev-meta code { color: #f3f4f6; word-break: break-all; }
    details { margin-top: 8px; }
    summary { cursor: pointer; font-size: 12px; color: #93c5fd; }
    pre { background: #0a0f1d; border: 1px solid #1e2842; border-radius: 8px; padding: 10px; overflow-x: auto; font-size: 12px; margin: 8px 0 0; }
    .empty { text-align: center; padding: 36px 16px; color: #9ca3af; font-size: 14px; }
    .auth-box { display: flex; gap: 8px; max-width: 460px; margin-top: 12px; }
    input[type="password"] { flex: 1; background: #0a0f1d; border: 1px solid #334155; border-radius: 8px; padding: 8px 10px; color: #f3f4f6; font-size: 14px; }
  </style>
</head>
<body>
  <div class="wrap">
    <div class="header">
      <div>
        <h1>OpenPayGate Callback Inspector</h1>
        <div class="sub">Cloudflare Workers Webhook &amp; EasyPay Callback Receiver Demo</div>
      </div>
    </div>

    <div class="pills">
      <span class="pill ${hasKV ? 'ok' : 'warn'}">Storage: ${hasKV ? 'KV Persistent (7d)' : 'In-Memory Isolate (ephemeral)'}</span>
      <span class="pill ${hasWebhookSecret ? 'ok' : allowUnverified ? 'warn' : 'err'}">WEBHOOK_SECRET: ${hasWebhookSecret ? 'Configured' : allowUnverified ? 'Missing (ALLOW_UNVERIFIED)' : 'Missing (500)'}</span>
      <span class="pill ${hasEasyPaySecret ? 'ok' : 'warn'}">EASYPAY_SECRET: ${hasEasyPaySecret ? 'Configured' : 'Not Set'}</span>
      <span class="pill ${hasInspectToken ? 'ok' : 'warn'}">Inspector Auth: ${hasInspectToken ? 'INSPECT_TOKEN Protected' : 'Open (set INSPECT_TOKEN to lock)'}</span>
    </div>

    <div class="card">
      <div class="endpoints">
        <div class="ep">
          <div class="ep-label">REST Webhook (POST)</div>
          <div class="ep-url">${escapeHtml(origin)}/webhook</div>
        </div>
        <div class="ep">
          <div class="ep-label">EasyPay Notify (GET)</div>
          <div class="ep-url">${escapeHtml(origin)}/easypay/notify</div>
        </div>
        <div class="ep">
          <div class="ep-label">Checkout Redirect / Return (GET)</div>
          <div class="ep-url">${escapeHtml(origin)}/return</div>
        </div>
      </div>
    </div>

    ${needsAuth ? `
    <div class="card" id="authCard">
      <div style="font-weight:600;margin-bottom:4px;">Inspector Token Required</div>
      <div class="sub">Enter your <code>INSPECT_TOKEN</code> to view received webhook events (stored in browser sessionStorage).</div>
      <form class="auth-box" id="authForm">
        <input type="password" id="tokenInput" placeholder="INSPECT_TOKEN" required />
        <button type="submit">Unlock</button>
      </form>
      <div id="authErr" style="color:#fca5a5;font-size:12px;margin-top:8px;"></div>
    </div>
    ` : ''}

    <div id="app" style="${needsAuth ? 'display:none' : ''}">
      <div class="toolbar">
        <button id="refreshBtn">Refresh</button>
        <button id="clearBtn" class="danger">Clear History</button>
        <span id="statusText" class="sub"></span>
        <label class="chk"><input type="checkbox" id="autoRefresh" checked /> Auto-refresh (3s)</label>
      </div>
      <div id="eventsList"><div class="empty">Loading events...</div></div>
    </div>
  </div>

  <script>
    const urlParams = new URLSearchParams(location.search);
    if (urlParams.get('token')) {
      sessionStorage.setItem('opg_inspect_token', urlParams.get('token'));
    }
    let token = sessionStorage.getItem('opg_inspect_token') || '';
    const needsAuth = ${needsAuth ? 'true' : 'false'};

    function esc(s) {
      return String(s ?? '').replace(/[&<>"']/g, (c) => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
    }

    function authHeaders() {
      return token ? { 'Authorization': 'Bearer ' + token } : {};
    }

    async function loadEvents() {
      const statusEl = document.getElementById('statusText');
      try {
        const res = await fetch('/events', { headers: authHeaders() });
        if (res.status === 401) {
          document.getElementById('app').style.display = 'none';
          const card = document.getElementById('authCard');
          if (card) card.style.display = 'block';
          const err = document.getElementById('authErr');
          if (err && token) err.textContent = 'Invalid INSPECT_TOKEN.';
          return;
        }
        const data = await res.json();
        document.getElementById('app').style.display = 'block';
        const card = document.getElementById('authCard');
        if (card) card.style.display = 'none';
        renderEvents(data.events || []);
        statusEl.textContent = 'Updated ' + new Date().toLocaleTimeString() + ' (' + (data.events || []).length + ' events)';
      } catch (e) {
        statusEl.textContent = 'Fetch failed: ' + e.message;
      }
    }

    function renderEvents(events) {
      const list = document.getElementById('eventsList');
      if (!events.length) {
        list.innerHTML = '<div class="empty">No callbacks received yet. Create a test order in OpenPayGate or send a signed POST to <code>/webhook</code>.</div>';
        return;
      }
      list.innerHTML = events.map((ev) => {
        const verClass = ev.verified ? 'ok' : (ev.http_status >= 400 ? 'err' : 'warn');
        const verLabel = ev.verified ? 'SIGNATURE VERIFIED' : (ev.http_status >= 400 ? 'REJECTED (' + ev.http_status + ')' : 'UNVERIFIED');
        const protoLabel = ev.protocol === 'easypay_md5' ? 'EasyPay MD5' : 'HMAC-SHA256';
        return '<div class="event">' +
          '<div class="ev-top">' +
            '<span class="pill">' + esc(protoLabel) + '</span>' +
            '<span class="pill ' + verClass + '">' + esc(verLabel) + '</span>' +
            '<span class="pill">' + esc(ev.event) + '</span>' +
            (ev.duplicate ? '<span class="pill warn">DUPLICATE</span>' : '') +
            '<span class="sub" style="margin-left:auto">' + esc(ev.received_at) + '</span>' +
          '</div>' +
          (ev.error ? '<div style="color:#fca5a5;font-size:12px;margin-bottom:8px;">' + esc(ev.error) + '</div>' : '') +
          '<div class="ev-meta">' +
            '<div><span>Order ID:</span> <code>' + esc(ev.order_id || '-') + '</code></div>' +
            '<div><span>Merchant Order:</span> <code>' + esc(ev.merchant_order_id || '-') + '</code></div>' +
            '<div><span>Amount:</span> <code>' + esc((ev.paid_amount || ev.expected_amount || '-') + (ev.asset ? ' ' + ev.asset : '') + (ev.chain ? ' (' + ev.chain + ')' : '')) + '</code></div>' +
            '<div><span>Tx Hash:</span> <code>' + esc(ev.tx_hash || '-') + '</code></div>' +
          '</div>' +
          '<details><summary>Raw Payload &amp; Headers</summary>' +
            '<pre>' + esc(JSON.stringify({ headers: ev.headers, payload: ev.payload }, null, 2)) + '</pre>' +
          '</details>' +
        '</div>';
      }).join('');
    }

    document.getElementById('refreshBtn')?.addEventListener('click', loadEvents);
    document.getElementById('clearBtn')?.addEventListener('click', async () => {
      await fetch('/events', { method: 'DELETE', headers: authHeaders() });
      loadEvents();
    });
    document.getElementById('authForm')?.addEventListener('submit', (e) => {
      e.preventDefault();
      token = document.getElementById('tokenInput').value.trim();
      sessionStorage.setItem('opg_inspect_token', token);
      loadEvents();
    });

    if (!needsAuth || token) {
      loadEvents();
    }
    setInterval(() => {
      const cb = document.getElementById('autoRefresh');
      if (cb && cb.checked && (!needsAuth || token)) {
        loadEvents();
      }
    }, 3000);
  </script>
</body>
</html>`;

  return new Response(html, {
    status: 200,
    headers: { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' },
  });
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const path = url.pathname.replace(/\/+$/, '') || '/';

    if (request.method === 'GET' && path === '/healthz') {
      return jsonResponse({
        ok: true,
        storage: env.WEBHOOK_EVENTS ? 'kv' : 'memory',
        webhook_secret_configured: Boolean((env.WEBHOOK_SECRET || '').trim()),
        easypay_secret_configured: Boolean((env.EASYPAY_SECRET || '').trim()),
        inspect_token_configured: Boolean((env.INSPECT_TOKEN || '').trim()),
        allow_unverified: isTruthy(env.ALLOW_UNVERIFIED),
        max_timestamp_skew_sec: parseMaxSkewSec(env),
      });
    }

    // Standard OpenPayGate REST Webhook (POST /webhook or POST /)
    if (request.method === 'POST' && (path === '/webhook' || path === '/')) {
      return handleStandardWebhook(request, url, env);
    }

    // EasyPay GET callback (/easypay/notify or /webhook?trade_no=...)
    if (
      request.method === 'GET' &&
      (path === '/easypay/notify' || (path === '/webhook' && url.searchParams.has('trade_no')))
    ) {
      return handleEasyPayCallback(request, url, env);
    }

    // Checkout redirect_url / EasyPay return_url
    if (request.method === 'GET' && path === '/return') {
      return handleReturnPage(url, env);
    }

    // JSON Events Inspector API
    if (path === '/events') {
      if (!isInspectAuthorized(request, url, env)) {
        return jsonResponse({ ok: false, error: 'unauthorized: provide INSPECT_TOKEN' }, 401);
      }
      if (request.method === 'GET') {
        const events = await listEvents(env);
        return jsonResponse({
          ok: true,
          storage: env.WEBHOOK_EVENTS ? 'kv' : 'memory',
          count: events.length,
          events,
        });
      }
      if (request.method === 'DELETE') {
        await clearEvents(env);
        return jsonResponse({ ok: true, cleared: true });
      }
      return jsonResponse({ ok: false, error: 'method not allowed' }, 405);
    }

    // Live Inspector UI
    if (request.method === 'GET' && path === '/') {
      const needsAuth = !isInspectAuthorized(request, url, env);
      return renderInspectorHTML(url, env, needsAuth);
    }

    return jsonResponse({ ok: false, error: 'not found' }, 404);
  },
};
