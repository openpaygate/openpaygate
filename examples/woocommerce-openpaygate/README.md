# OpenPayGate for WooCommerce

Drop-in WordPress / WooCommerce payment gateway plugin for accepting **100% non-custodial multi-chain USDT & USDC** payments with **0% transaction fees**.

## Installation

1. Copy the `woocommerce-openpaygate/` directory into your WordPress plugins folder:
   ```text
   wp-content/plugins/woocommerce-openpaygate/woocommerce-openpaygate.php
   ```
   (Or zip `woocommerce-openpaygate/` and upload it via **WordPress Admin → Plugins → Add New → Upload Plugin**.)
2. Activate **OpenPayGate for WooCommerce**.
3. Go to **WooCommerce → Settings → Payments → OpenPayGate (USDT / USDC)** and enter:
   - **OpenPayGate Base URL**: e.g. `https://pay.yourdomain.com`
   - **Project API Key**, **API Secret**, and **Webhook Secret** from your OpenPayGate Admin Console.
   - Leave **Default Chain / Asset** blank to let customers pick any enabled chain/token on the hosted checkout page.

## How It Works

- On checkout, the plugin creates a signed order via `POST /v1/orders` with an `Idempotency-Key` and redirects the customer to OpenPayGate's hosted SSE checkout.
- When on-chain confirmations finish, OpenPayGate sends a signed webhook (`X-Webhook-Timestamp` + `X-Webhook-Signature`) to `/?wc-api=wc_gateway_openpaygate`.
- The plugin verifies the HMAC-SHA256 signature (with 5-minute replay window) and marks the WooCommerce order as paid idempotently, or places it `on-hold` for `underpaid` / `late_paid` / `reorged` alerts.
