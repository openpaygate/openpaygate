import crypto from 'node:crypto';
import http from 'node:http';

const {
  TELEGRAM_BOT_TOKEN = '',
  OPENPAYGATE_BASE_URL = 'http://localhost:8080',
  OPENPAYGATE_API_KEY = '',
  OPENPAYGATE_API_SECRET = '',
  OPENPAYGATE_WEBHOOK_SECRET = '',
  PUBLIC_WEBHOOK_URL = '',
  PORT = '3001',
} = process.env;

if (!TELEGRAM_BOT_TOKEN || !OPENPAYGATE_API_KEY || !OPENPAYGATE_API_SECRET || !OPENPAYGATE_WEBHOOK_SECRET) {
  console.error('Missing required env vars: TELEGRAM_BOT_TOKEN, OPENPAYGATE_API_KEY, OPENPAYGATE_API_SECRET, OPENPAYGATE_WEBHOOK_SECRET');
  process.exit(1);
}

const BASE_URL = OPENPAYGATE_BASE_URL.replace(/\/+$/, '');
const TG_API = `https://api.telegram.org/bot${TELEGRAM_BOT_TOKEN}`;

// Demo product catalog — replace with your DB or digital goods inventory.
const PRODUCTS = {
  pro_month: { id: 'pro_month', name: 'Pro Plan (30 Days)', priceUSD: '9.90' },
  vip_year: { id: 'vip_year', name: 'VIP Annual Pass', priceUSD: '79.00' },
};

// In-memory order -> Telegram chat mapping (use SQLite/Postgres in production).
const pendingOrders = new Map();

function signAPIRequest(ts, method, path, rawBody) {
  return crypto
    .createHmac('sha256', OPENPAYGATE_API_SECRET)
    .update(`${ts}.${method}.${path}.${rawBody}`)
    .digest('hex');
}

function verifyWebhookSignature(ts, rawBody, signature) {
  const tsNum = Number(ts);
  if (!Number.isInteger(tsNum) || Math.abs(Math.floor(Date.now() / 1000) - tsNum) > 300) {
    return false;
  }
  const expected = crypto
    .createHmac('sha256', OPENPAYGATE_WEBHOOK_SECRET)
    .update(`${ts}.${rawBody}`)
    .digest('hex');
  const a = Buffer.from(expected, 'utf8');
  const b = Buffer.from(String(signature || '').toLowerCase(), 'utf8');
  return a.length === b.length && crypto.timingSafeEqual(a, b);
}

async function tgCall(method, payload) {
  const res = await fetch(`${TG_API}/${method}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  return res.json();
}

async function createOpenPayGateOrder({ chatId, userId, product }) {
  const merchantOrderId = `tg_${userId}_${Date.now()}`;
  const path = '/v1/orders';
  const bodyObj = {
    merchant_order_id: merchantOrderId,
    fiat_currency: 'USD',
    fiat_amount: product.priceUSD,
    metadata: { telegram_chat_id: chatId, telegram_user_id: userId, product_id: product.id },
  };
  if (PUBLIC_WEBHOOK_URL) {
    bodyObj.notify_url = PUBLIC_WEBHOOK_URL;
  }
  const rawBody = JSON.stringify(bodyObj);
  const ts = String(Math.floor(Date.now() / 1000));
  const sig = signAPIRequest(ts, 'POST', path, rawBody);

  const res = await fetch(`${BASE_URL}${path}`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-API-Key': OPENPAYGATE_API_KEY,
      'X-Timestamp': ts,
      'X-Signature': sig,
      'Idempotency-Key': merchantOrderId,
    },
    body: rawBody,
  });
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || `HTTP ${res.status}`);
  }
  pendingOrders.set(merchantOrderId, { chatId, userId, product, fulfilled: false });
  return { merchantOrderId, ...data };
}

async function handleTelegramUpdate(update) {
  if (update.message?.text) {
    const chatId = update.message.chat.id;
    const text = update.message.text.trim();
    if (text === '/start' || text === '/buy') {
      await tgCall('sendMessage', {
        chat_id: chatId,
        text: 'Welcome! Choose a plan to pay with USDT / USDC (0% fees, direct to wallet):',
        reply_markup: {
          inline_keyboard: Object.values(PRODUCTS).map((p) => [
            { text: `${p.name} — $${p.priceUSD}`, callback_data: `buy:${p.id}` },
          ]),
        },
      });
    }
    return;
  }

  if (update.callback_query?.data?.startsWith('buy:')) {
    const cq = update.callback_query;
    const productId = cq.data.slice(4);
    const product = PRODUCTS[productId];
    await tgCall('answerCallbackQuery', { callback_query_id: cq.id });
    if (!product) return;

    try {
      const order = await createOpenPayGateOrder({
        chatId: cq.message.chat.id,
        userId: cq.from.id,
        product,
      });
      await tgCall('sendMessage', {
        chat_id: cq.message.chat.id,
        text: `Order created for *${product.name}* ($${product.priceUSD} USD).\nOrder ID: \`${order.order_id}\`\n\nClick below to choose your preferred chain (Tron / Solana / Base / BSC / ETH) and complete payment:`,
        parse_mode: 'Markdown',
        reply_markup: {
          inline_keyboard: [[{ text: 'Pay with USDT / USDC', url: order.checkout_url }]],
        },
      });
    } catch (err) {
      await tgCall('sendMessage', {
        chat_id: cq.message.chat.id,
        text: `Failed to create payment order: ${err.message}`,
      });
    }
  }
}

// 1. Webhook HTTP server for OpenPayGate callbacks
const MAX_WEBHOOK_BYTES = 1024 * 1024;
const server = http.createServer((req, res) => {
  const pathname = new URL(req.url || '/', 'http://localhost').pathname;
  if (req.method !== 'POST' || pathname !== '/webhook/openpaygate') {
    res.writeHead(404).end('not found');
    return;
  }
  const chunks = [];
  let totalBytes = 0;
  let aborted = false;
  req.on('data', (c) => {
    totalBytes += c.length;
    if (totalBytes > MAX_WEBHOOK_BYTES) {
      aborted = true;
      res.writeHead(413).end('payload too large');
      req.destroy();
      return;
    }
    chunks.push(c);
  });
  req.on('end', async () => {
    if (aborted) return;
    const rawBody = Buffer.concat(chunks).toString('utf8');
    const ts = req.headers['x-webhook-timestamp'];
    const sig = req.headers['x-webhook-signature'];

    if (!verifyWebhookSignature(ts, rawBody, sig)) {
      res.writeHead(401).end('invalid signature');
      return;
    }

    let payload;
    try {
      payload = JSON.parse(rawBody);
    } catch {
      res.writeHead(400).end('invalid json');
      return;
    }

    const event = payload.event;
    const data = payload.data || {};
    const record = pendingOrders.get(data.merchant_order_id);

    if (record && !record.fulfilled && (event === 'order.paid' || event === 'order.overpaid')) {
      record.fulfilled = true;
      await tgCall('sendMessage', {
        chat_id: record.chatId,
        text: `Payment confirmed!\n\nItem: *${record.product.name}*\nPaid: \`${data.paid_amount} ${data.asset}\` on \`${data.chain}\`\nTx: \`${data.tx_hash || '-'}\`\n\nYour access is now active.`,
        parse_mode: 'Markdown',
      });
    }

    res.writeHead(200).end('ok');
  });
});

server.listen(Number(PORT), () => {
  console.log(`OpenPayGate Telegram Bot webhook listening on :${PORT}/webhook/openpaygate`);
});

// 2. Simple Telegram long-polling loop
let offset = 0;
async function pollTelegram() {
  while (true) {
    try {
      const res = await fetch(`${TG_API}/getUpdates?timeout=25&offset=${offset}`);
      const json = await res.json();
      if (json.ok && Array.isArray(json.result)) {
        for (const upd of json.result) {
          offset = upd.update_id + 1;
          await handleTelegramUpdate(upd);
        }
      }
    } catch (err) {
      console.error('Telegram poll error:', err.message);
      await new Promise((r) => setTimeout(r, 3000));
    }
  }
}

pollTelegram();
