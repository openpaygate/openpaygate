<p align="center">
  <img src="./docs/images/openpaygate-logo-rounded.svg" alt="OpenPayGate Logo" width="84" height="84" />
</p>

<h1 align="center">OpenPayGate</h1>

<p align="center">
  <strong>Open-source, self-hosted, 100% non-custodial multi-chain stablecoin (USDT / USDC) payment gateway</strong><br/>
  0% transaction fees · Zero private keys stored · Single Go binary + SQLite · 1-command Docker deployment
</p>

<p align="center">
  <a href="https://demo-openpaygate.web3libs.cn.eu.org"><strong>Live Demo (30s)</strong></a> ·
  <a href="https://openpaygate.github.io/">Official Website</a> ·
  <a href="https://openpaygate.github.io/llms.txt">llms.txt</a> ·
  English | <a href="./README_ZH.md">简体中文</a>
</p>

---

## Screenshots

<table>
  <tr>
    <td align="center" width="50%">
      <strong>Hosted Multi-Chain Checkout (SSE Real-Time)</strong><br/>
      <img src="./docs/images/checkout.png" alt="OpenPayGate Hosted Checkout" width="100%" />
    </td>
    <td align="center" width="50%">
      <strong>Admin Console &amp; Live Chain Scanner Health</strong><br/>
      <img src="./docs/images/admin-overview.png" alt="OpenPayGate Admin Console" width="100%" />
    </td>
  </tr>
</table>

---

## Why OpenPayGate?

Funds go **directly from the customer's wallet to your own wallet address**. OpenPayGate never generates custodial wallets, never holds private keys, never pools funds, and never charges percentage commissions.

| Feature | OpenPayGate (Open-Source) | DujiaoPay (Closed) | NOWPayments (Custodial) | BTCPay Server |
| :--- | :--- | :--- | :--- | :--- |
| **Custody Model** | 100% Non-custodial | Non-custodial | Custodial (0.5%+ fee) | Non-custodial |
| **Transaction Fee** | **0%** | 0% (Paid SaaS / \$300/mo self-host) | 0.5% – 1% | 0% |
| **Multi-Chain USDT/USDC** | Tron, Solana, BSC, Base, Ethereum, Polygon, Arbitrum | Yes | Yes | BTC/LN focused |
| **Deployment** | Single Go binary + SQLite (`1C1G VPS`) | Closed SaaS / Paid license | SaaS only | Heavy full-node stack |
| **Reorg & Orphan Tx Guard** | Built-in Reorg rollback + Orphan 1-click bind | Partial | Managed | Built-in (BTC) |
| **EasyPay Compatibility** | Built-in (`/easypay/submit.php` & `mapi.php`) | Yes | No | No |
| **Local Sandbox / Faucet** | Foundry Anvil (`:8545`) + Web Faucet (`:8546`) | No | Sandbox API | Regtest |

---

## Documentation

* **[REST API & Webhook Reference](./docs/API.md)** · **[OpenAPI 3.1 Spec](./docs/openapi.yaml)** — HMAC-SHA256 signing, order endpoints, SSE events, Webhook verification & retry policy
* **[EasyPay Integration Guide](./docs/EASYPAY.md)** — Drop-in setup for Dujiaoka, V2Board, XBoard, etc.
* **[Production Deployment & Ops](./docs/DEPLOYMENT.md)** — Pre-built Docker images, Caddy/Nginx HTTPS + SSE config, RPC rate-limit tips, SQLite WAL backup
* **[Ecosystem Plugins & SDK Examples](./examples/)** — [WooCommerce Plugin](./examples/woocommerce-openpaygate/) · [Telegram Bot](./examples/telegram-bot/) · [Cloudflare Worker](./examples/cloudflare-worker/) · [Node.js](./examples/nodejs/index.mjs) · [Python](./examples/python/client.py) · [Go](./examples/go/main.go) · [PHP](./examples/php/client.php)
* **[Security Policy](./SECURITY.md)** · **[Contributing Guide](./CONTRIBUTING.md)** · **[Changelog](./CHANGELOG.md)**

---

## 3-Minute Local Sandbox (Powered by Foundry Anvil)

> **Want to try it right now without Docker?** Open the hosted **[Live Demo Sandbox](https://demo-openpaygate.web3libs.cn.eu.org)** (zero-wallet, zero-login, real Foundry Anvil EVM node, live HMAC-SHA256 webhook verification; auto-resets every 6h).

Want to experience the full **Order → Real ERC-20 Transfer (Web Faucet or MetaMask) → Real-time SSE Checkout → Real Reorg Guard → Webhook** loop locally without spending real crypto?

`docker-compose.test.yml` spins up a **real local EVM node via Foundry `anvil`** (`:8545`, Chain ID `8453`), automatically injects [MockERC20.sol](./sandbox/src/MockERC20.sol) at the real mainnet Base USDC / BSC USDT contract addresses, and launches a visual Web Faucet (`:8546`):

```bash
git clone https://github.com/openpaygate/openpaygate.git
cd openpaygate
docker compose -f docker-compose.test.yml up dev
```

1. Open **`http://localhost:8080/admin`**, complete first-time setup, create a Project, and add a watch-only wallet (e.g. `base` / `USDC` with any `0x...` address such as `0x1111111111111111111111111111111111111111`).
2. Click **Create Test Order** in the Admin Console and open the generated Checkout URL.
3. Pay using **either** method:
   * **One-Click Web Faucet**: Open **`http://localhost:8546`**, paste the checkout address & exact decimal amount, click **Broadcast ERC-20 Transfer**, then click **Mine 20 Blocks**.
   * **Real MetaMask / OKX Wallet**: Add a custom network (`RPC: http://localhost:8545`, `Chain ID: 8453`), import Anvil's pre-funded test key shown on `:8546`, and click **Connect Wallet** directly on the OpenPayGate checkout page!
4. Watch the checkout page turn green in real time via SSE — or click **Trigger Real Reorg (`evm_revert`)** on `:8546` to verify reorg rollback protection.

---

## Quick Start (Docker Compose — Pre-Built Image by Default)

`docker-compose.yml` uses the pre-built multi-arch image by default (safe on `1C1G VPS` with zero on-server compilation) and includes an optional automatic HTTPS Caddy profile:

```bash
git clone https://github.com/openpaygate/openpaygate.git
cd openpaygate
cp .env.example .env
# 1. Generate APP_MASTER_KEY: docker compose run --rm openpaygate gen-key
#    Paste it into .env and set APP_BASE_URL (e.g. https://pay.yourdomain.com)
# 2. Start OpenPayGate:
docker compose up -d
# Or start with built-in automatic HTTPS + SSE-ready Caddy proxy (set APP_DOMAIN in .env):
# docker compose --profile caddy up -d
```

1. Open `http://localhost:8080/admin` (or `https://pay.yourdomain.com/admin`) and complete **First-Time Setup** (bilingual EN/ZH UI with built-in TOTP 2FA).
2. Create a **Project** and save your `api_key`, `api_secret`, `webhook_secret` (and `easypay_secret` if EasyPay is enabled; rotatable anytime from the Admin Console).
3. Add your public **watch-only wallet addresses** (Tron `USDT`, Solana `USDC`/`USDT`, BSC `USDT`/`USDC`, Base `USDC`, or enable `SOLANA_RPC_URLS` / `ETH_RPC_URLS` / `POLYGON_RPC_URLS` / `ARBITRUM_RPC_URLS` in `.env` or Admin UI).
4. Before going live, review [Production Deployment & Ops](./docs/DEPLOYMENT.md) for rate markup/overrides, dedicated RPCs, `reset-password` CLI recovery, and SQLite WAL backups.

> **Testing over plain HTTP (`http://<VPS-IP>:8080/admin`)?** Keep `SESSION_COOKIE_SECURE=false` in `.env` until you put OpenPayGate behind HTTPS (Caddy / Nginx / Cloudflare), then switch it to `true`.

---

## Core Architecture

```mermaid
flowchart TB
    subgraph External["Clients & Merchants"]
        Merchant["Merchant Backend (Node / Python / Go / PHP)"]
        EasyPaySys["EasyPay Ecosystem (Dujiaoka / V2Board)"]
        Payer["Payer Wallet (TronLink / MetaMask / Exchange)"]
        AdminUser["Admin Browser"]
    end

    subgraph Binary["OpenPayGate Single Binary (Go 1.23+, CGO_ENABLED=0)"]
        subgraph Edge["HTTP Edge (Chi Router)"]
            V1API["REST & Checkout API (/v1/* + SSE)"]
            EasyPayAPI["EasyPay Adapter (/easypay/submit.php)"]
            AdminAPI["Admin API (/admin/api/*, Cookie+CSRF)"]
            SPA["Embedded Vite React SPA (embed.FS)"]
        end

        subgraph Core["Domain & Services (Unidirectional -> pkg/domain)"]
            OrderSvc["Order Service & Random Fingerprint (pkg/order)"]
            RateSvc["Multi-Source Rate Provider (pkg/rate)"]
            SettleSvc["Settlement Engine: Match / Orphan / Reorg / Grace (pkg/settlement)"]
            Security["Security: AES-GCM / HMAC / Anti-DNS-Rebinding SSRF"]
            ChainReg["Chain Registry: Contracts / Decimals / Address Norm"]
        end

        subgraph Workers["Background Workers (Graceful Shutdown)"]
            ScanMgr["Multi-Chain Scanner Manager (pkg/scanner)"]
            RPCPool["Multi-Node RPC Circuit Breaker (EVM Chunked / Tron / Solana)"]
            WHWorker["Outbox Webhook Dispatcher (Exponential Backoff)"]
        end
    end

    subgraph Storage["Persistence Layer"]
        SQLite["SQLite WAL (modernc.org/sqlite, R/W Pools, Partial Unique Index)"]
        PG["PostgreSQL 16+ & Redis (v0.2 / SaaS Mode)"]
    end

    subgraph Blockchain["Blockchains & Merchant Wallets"]
        RPC["Multi-Chain RPC Nodes (TronGrid / BSC / Base / ETH / Polygon / Arbitrum)"]
        MerchantWallet["Merchant Own Wallet (Watch-Only Public Address)"]
    end

    Payer -. "100% Non-Custodial Direct Stablecoin Transfer" .-> MerchantWallet
    Merchant -->|"HMAC-SHA256"| V1API
    EasyPaySys -->|"Isolated MD5 Secret"| EasyPayAPI
    Payer -->|"QR / Wallet / Switch Chain / SSE"| SPA
    SPA --> V1API
    AdminUser --> SPA
    SPA --> AdminAPI

    V1API --> OrderSvc
    EasyPayAPI --> OrderSvc
    AdminAPI --> SettleSvc
    OrderSvc --> RateSvc
    OrderSvc --> ChainReg
    OrderSvc --> Security

    OrderSvc --> SQLite
    SettleSvc -->|"RunInTx Atomic Outbox"| SQLite
    WHWorker -->|"Claim Due Jobs"| SQLite
    WHWorker -->|"SSRF-Safe HTTP + HMAC"| Merchant

    ScanMgr --> RPCPool
    RPCPool -->|"eth_getLogs Chunked / TRC20"| RPC
    RPC -. "Transfer Events" .- MerchantWallet
    ScanMgr -->|"TransferHandler Callback"| SettleSvc
    SQLite -. "v0.2 Seamless Switch" .-> PG
```

* **Single Binary, Zero CGO**: Pure-Go `modernc.org/sqlite` (WAL mode, separate read/write pools) + embedded Vite React SPA (`embed.FS`), auto-loads `.env` when run directly.
* **Transactional Outbox**: On-chain tx upsert, optimistic-locked order state transition, and webhook queueing commit atomically in one database transaction.
* **Collision-Safe Amount Fingerprinting**: Randomized decimal tail allocation backed by a database Partial Unique Index (`idx_orders_active_fingerprint`).
* **Hardened Security**: Custom `DialContext` SSRF protection (blocks IPv4/IPv6 private ranges, DNS rebinding, and 30x redirects), AES-256-GCM secret encryption, HMAC-SHA256 API/Webhook signatures, and HttpOnly DB-backed Admin Sessions with CSRF tokens.

---

## Local Development

```bash
# 1. Build embedded frontend SPA
cd web && npm install && npm run build && cd ..

# 2. Run Go unit & E2E Reorg/Outbox tests
go test -v ./...

# 3. Build static single binary (automatically reads .env in working directory)
CGO_ENABLED=0 go build -o openpaygate ./cmd/server
cp .env.example .env
./openpaygate serve
```

---

## Supported Chains & Default Confirmations

OpenPayGate natively supports **7 blockchains (12 stablecoin contracts)** out of the box. Confirmations and reorg lookback windows are defined in [pkg/chain/registry.go](./pkg/chain/registry.go):

| Chain | Standard | Supported Stablecoins | Default Confirmations | Reorg Lookback |
| :--- | :--- | :--- | :---: | :---: |
| **Tron** | TRC-20 | `USDT` | 19 blocks | 20 blocks |
| **Solana** | SPL | `USDC`, `USDT` | 32 blocks (finalized) | 64 blocks |
| **BNB Smart Chain** | BEP-20 (`56`) | `USDT`, `USDC` | 15 blocks | 20 blocks |
| **Base** | ERC-20 (`8453`) | `USDC` | 20 blocks | 30 blocks |
| **Ethereum** | ERC-20 (`1`) | `USDT`, `USDC` | 12 blocks | 12 blocks |
| **Polygon PoS** | ERC-20 (`137`) | `USDC`, `USDT0` (`USDT`) | 20 blocks | 64 blocks |
| **Arbitrum One** | ERC-20 (`42161`) | `USDC`, `USDT0` (`USDT`) | 12 blocks | 20 blocks |

---

## Real-World Payment FAQ

* **What if a customer withdraws from an exchange (Binance / OKX) and the withdrawal fee reduces the received amount?**
  The hosted checkout prominently reminds payers that the **exact net arrival amount** must match the displayed fingerprint (including decimal digits) and recommends paying from a self-custody wallet or adding the exchange withdrawal fee on top. If a short-paid transfer still arrives, OpenPayGate captures it in the **Orphan Transaction Ledger** inside `/admin`, where you can verify the on-chain tx and bind it to the order in one click.
* **What if a wallet or exchange truncates decimal precision?**
  Amount fingerprints default to 4 decimal places (`0.0001`–`0.9999`), which is supported by major wallets (MetaMask, OKX Wallet, TronLink, Trust Wallet, Phantom) and exchange withdrawals on Tron/BSC/Base/Solana. Any rounded or unmatched transfer is never lost — it lands in the Orphan Ledger for 1-click manual reconciliation.

---

## Roadmap

* **`v0.1.x` (Current)**: 7 chains / 12 stablecoins, pure-Go single binary + SQLite WAL, Reorg guard, Orphan Ledger, CSV reconciliation export, Prometheus `/metrics`, OpenAPI 3.1 spec, EasyPay compatibility, WooCommerce plugin & Telegram Bot template, Foundry Anvil sandbox.
* **`v0.2` (Planned)**: PostgreSQL 16+ & Redis storage backend for horizontal scaling, xPub HD address derivation.
* **`v0.3` (Planned)**: WHMCS plugin, multi-currency invoice reporting, additional L2 / stablecoin networks.

---

## License, AGPL-3.0 FAQ & Commercial Licensing

OpenPayGate is licensed under **AGPL-3.0** — see [LICENSE](./LICENSE).

* **Does integrating OpenPayGate via REST API, Webhook, or EasyPay trigger AGPL?**
  **No.** Calling OpenPayGate over HTTP APIs or receiving Webhooks from your proprietary e-commerce site, SaaS app, or bot does **not** require you to open-source your own application. AGPL-3.0 only applies if you modify and distribute/host the OpenPayGate server software itself.
* **Need a Commercial License or Enterprise Support?**
  If you want to embed, white-label, or modify OpenPayGate in a proprietary offering without AGPL-3.0 obligations — or need dedicated integration support — please reach out via [GitHub Discussions](https://github.com/openpaygate/openpaygate/discussions).

## Disclaimer

OpenPayGate is strictly open-source blockchain event monitoring and notification software. It does not custody funds, process fiat currency, or act as a money transmitter. Users are solely responsible for complying with applicable laws in their jurisdiction.
