# OpenPayGate Telegram Store Bot (Zero-Dependency Node.js)

A minimal, zero-dependency Node.js 20+ Telegram Bot template for selling digital goods, SaaS plans, or group memberships with **OpenPayGate** (100% non-custodial USDT / USDC).

## Features

- `/start` & `/buy` interactive inline keyboard catalog
- Creates signed OpenPayGate orders (`POST /v1/orders`) with `Idempotency-Key` and deferred chain selection
- Built-in `/webhook/openpaygate` endpoint with constant-time HMAC-SHA256 verification (`X-Webhook-Timestamp` + `X-Webhook-Signature`)
- Instant automatic Telegram fulfillment message upon `order.paid` / `order.overpaid`

## Quick Start

```bash
export TELEGRAM_BOT_TOKEN="123456:ABC-..."
export OPENPAYGATE_BASE_URL="https://pay.yourdomain.com"
export OPENPAYGATE_API_KEY="opg_live_..."
export OPENPAYGATE_API_SECRET="your_api_secret"
export OPENPAYGATE_WEBHOOK_SECRET="your_webhook_secret"
export PUBLIC_WEBHOOK_URL="https://bot.yourdomain.com/webhook/openpaygate" # optional if set on Project
export PORT=3001

node bot.mjs
```
