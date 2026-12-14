import test from 'node:test';
import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import worker, {
  computeEasyPayMD5,
  computeWebhookSignature,
  md5Hex,
  verifyEasyPaySignature,
  verifyWebhookSignature,
} from '../src/index.js';

const TEST_ORIGIN = ['https:', '', 'worker.example.test'].join('/');

function makeReq(path, init) {
  return new Request(`${TEST_ORIGIN}${path}`, init);
}

function createMemoryKV() {
  const map = new Map();
  return {
    async get(key) {
      return map.has(key) ? map.get(key) : null;
    },
    async put(key, value) {
      map.set(key, String(value));
    },
    async delete(key) {
      map.delete(key);
    },
  };
}

test('md5Hex matches Node crypto MD5 for RFC 1321 vectors, boundary lengths, and UTF-8', () => {
  const inputs = [
    '',
    'a',
    'abc',
    'message digest',
    'abcdefghijklmnopqrstuvwxyz',
    'a'.repeat(55),
    'a'.repeat(56),
    'a'.repeat(64),
    'a'.repeat(128),
    'money=19.90&name=会员月卡&out_trade_no=ORD-001&pid=pk_123&trade_no=ord_123&trade_status=TRADE_SUCCESS&type=usdtmy_secret_key',
  ];
  for (const input of inputs) {
    const expected = crypto.createHash('md5').update(input, 'utf8').digest('hex');
    assert.equal(md5Hex(input), expected, `mismatch for input length ${input.length}`);
  }
});

test('standard HMAC-SHA256 webhook: verifies valid payload, records event, and detects duplicates', async () => {
  const kv = createMemoryKV();
  const env = {
    WEBHOOK_SECRET: 'whsec_test_123456',
    WEBHOOK_EVENTS: kv,
    MAX_TIMESTAMP_SKEW_SEC: '300',
  };

  const payload = JSON.stringify({
    event: 'order.paid',
    timestamp: Math.floor(Date.now() / 1000),
    data: {
      order_id: 'ord_01test',
      merchant_order_id: 'MERCH-1001',
      status: 'paid',
      chain: 'arbitrum',
      asset: 'USDC',
      expected_amount: '0.1003',
      paid_amount: '0.1003',
      tx_hash: '0xabc123',
      tx_hashes: ['0xabc123'],
    },
  });
  const ts = String(Math.floor(Date.now() / 1000));
  const sig = await computeWebhookSignature(env.WEBHOOK_SECRET, ts, payload);

  // Cross-check against Node.js crypto.createHmac
  const nodeSig = crypto
    .createHmac('sha256', env.WEBHOOK_SECRET)
    .update(`${ts}.${payload}`)
    .digest('hex');
  assert.equal(sig, nodeSig);
  assert.equal(await verifyWebhookSignature(env.WEBHOOK_SECRET, ts, payload, sig), true);

  const req1 = makeReq('/webhook', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Webhook-Id': 'wh_dedup_01',
      'X-Webhook-Timestamp': ts,
      'X-Webhook-Signature': sig,
    },
    body: payload,
  });

  const res1 = await worker.fetch(req1, env);
  assert.equal(res1.status, 200);
  const body1 = await res1.json();
  assert.equal(body1.ok, true);
  assert.equal(body1.verified, true);
  assert.equal(body1.duplicate, false);
  assert.equal(body1.order_id, 'ord_01test');

  // Replay same X-Webhook-Id -> still 200 OK, duplicate = true
  const req2 = makeReq('/webhook', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Webhook-Id': 'wh_dedup_01',
      'X-Webhook-Timestamp': ts,
      'X-Webhook-Signature': sig,
    },
    body: payload,
  });
  const res2 = await worker.fetch(req2, env);
  assert.equal(res2.status, 200);
  const body2 = await res2.json();
  assert.equal(body2.duplicate, true);

  // Check /events
  const listRes = await worker.fetch(makeReq('/events'), env);
  assert.equal(listRes.status, 200);
  const listBody = await listRes.json();
  assert.equal(listBody.storage, 'kv');
  assert.equal(listBody.count, 2);
  assert.equal(listBody.events[0].duplicate, true);
  assert.equal(listBody.events[1].tx_hash, '0xabc123');
});

test('standard webhook rejects invalid signature and expired timestamp', async () => {
  const env = {
    WEBHOOK_SECRET: 'whsec_test_123456',
    WEBHOOK_EVENTS: createMemoryKV(),
    MAX_TIMESTAMP_SKEW_SEC: '300',
  };
  const payload = '{"event":"order.paid","data":{"order_id":"ord_bad"}}';
  const nowTs = String(Math.floor(Date.now() / 1000));

  // Bad signature
  const badSigRes = await worker.fetch(
    makeReq('/webhook', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Webhook-Id': 'wh_bad_sig',
        'X-Webhook-Timestamp': nowTs,
        'X-Webhook-Signature': '0'.repeat(64),
      },
      body: payload,
    }),
    env,
  );
  assert.equal(badSigRes.status, 401);

  // Stale timestamp (10 minutes old)
  const staleTs = String(Math.floor(Date.now() / 1000) - 600);
  const staleSig = await computeWebhookSignature(env.WEBHOOK_SECRET, staleTs, payload);
  const staleRes = await worker.fetch(
    makeReq('/webhook', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Webhook-Id': 'wh_stale',
        'X-Webhook-Timestamp': staleTs,
        'X-Webhook-Signature': staleSig,
      },
      body: payload,
    }),
    env,
  );
  assert.equal(staleRes.status, 401);
});

test('missing WEBHOOK_SECRET returns 500 by default and 200 when ALLOW_UNVERIFIED=true', async () => {
  const payload = '{"event":"order.paid","data":{"order_id":"ord_nosecret"}}';

  const resStrict = await worker.fetch(
    makeReq('/webhook', { method: 'POST', body: payload }),
    { WEBHOOK_EVENTS: createMemoryKV(), ALLOW_UNVERIFIED: 'false' },
  );
  assert.equal(resStrict.status, 500);

  const resAllow = await worker.fetch(
    makeReq('/webhook', { method: 'POST', body: payload }),
    { WEBHOOK_EVENTS: createMemoryKV(), ALLOW_UNVERIFIED: 'true' },
  );
  assert.equal(resAllow.status, 200);
  const body = await resAllow.json();
  assert.equal(body.verified, false);
});

test('EasyPay GET callback verifies MD5 and returns plain "success"', async () => {
  const secret = 'ep_secret_xyz';
  const env = {
    EASYPAY_SECRET: secret,
    WEBHOOK_EVENTS: createMemoryKV(),
  };

  const params = new URLSearchParams({
    pid: 'pk_live_01',
    trade_no: 'ord_ep_123',
    out_trade_no: 'SHOP-9988',
    type: 'usdt',
    name: 'VIP订阅',
    money: '9.90',
    trade_status: 'TRADE_SUCCESS',
    param: 'uid=42',
  });
  const sign = computeEasyPayMD5(params, secret);
  params.set('sign', sign);
  params.set('sign_type', 'MD5');
  assert.equal(verifyEasyPaySignature(params, secret), true);

  const okRes = await worker.fetch(
    makeReq(`/easypay/notify?${params.toString()}`),
    env,
  );
  assert.equal(okRes.status, 200);
  assert.equal(await okRes.text(), 'success');

  // Tampered amount -> 401
  params.set('money', '0.01');
  const badRes = await worker.fetch(
    makeReq(`/easypay/notify?${params.toString()}`),
    env,
  );
  assert.equal(badRes.status, 401);
});

test('INSPECT_TOKEN protects /events and supports Bearer / query token', async () => {
  const env = {
    INSPECT_TOKEN: 'my_secret_dashboard_token',
    WEBHOOK_EVENTS: createMemoryKV(),
  };

  const unauth = await worker.fetch(makeReq('/events'), env);
  assert.equal(unauth.status, 401);

  const bearerOk = await worker.fetch(
    makeReq('/events', {
      headers: { Authorization: 'Bearer my_secret_dashboard_token' },
    }),
    env,
  );
  assert.equal(bearerOk.status, 200);

  const queryOk = await worker.fetch(
    makeReq('/events?token=my_secret_dashboard_token'),
    env,
  );
  assert.equal(queryOk.status, 200);
});

test('fault injection works only when ENABLE_TEST_FAULTS=true', async () => {
  const env = {
    WEBHOOK_SECRET: 'whsec_fault_test',
    WEBHOOK_EVENTS: createMemoryKV(),
    ENABLE_TEST_FAULTS: 'true',
  };
  const payload = '{"event":"order.paid","data":{"order_id":"ord_retry"}}';
  const ts = String(Math.floor(Date.now() / 1000));
  const sig = await computeWebhookSignature(env.WEBHOOK_SECRET, ts, payload);

  const res = await worker.fetch(
    makeReq('/webhook?force_status=503', {
      method: 'POST',
      headers: {
        'X-Webhook-Id': 'wh_retry_1',
        'X-Webhook-Timestamp': ts,
        'X-Webhook-Signature': sig,
      },
      body: payload,
    }),
    env,
  );
  assert.equal(res.status, 503);
});

test('GET /healthz and GET /return respond with 200', async () => {
  const env = { WEBHOOK_SECRET: 'whsec_1', EASYPAY_SECRET: 'ep_1' };

  const health = await worker.fetch(makeReq('/healthz'), env);
  assert.equal(health.status, 200);
  const hJson = await health.json();
  assert.equal(hJson.ok, true);
  assert.equal(hJson.webhook_secret_configured, true);

  const ret = await worker.fetch(
    makeReq('/return?order_id=ord_1&status=paid'),
    env,
  );
  assert.equal(ret.status, 200);
  assert.match(await ret.text(), /Returned from OpenPayGate Checkout/);
});
