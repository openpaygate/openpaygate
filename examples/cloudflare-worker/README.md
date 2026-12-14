# OpenPayGate Cloudflare Workers 回调测试 Demo

零第三方运行时依赖的 **Cloudflare Workers** 回调接收与可视化验签工具，专为快速验证线上 `openpaygate-live` 实例的 Webhook / 易支付（EasyPay）异步通知与回跳页面而设计。

## 功能特性

* **双协议完整验签**：
  * `POST /webhook`（或 `POST /`）：标准 OpenPayGate REST Webhook，使用 Web Crypto `HMAC-SHA256` 常量时间验签（`${X-Webhook-Timestamp}.${rawBody}`）+ 时间戳防重放校验 + `X-Webhook-Id` 幂等去重标记。
  * `GET /easypay/notify`（或 `GET /webhook?trade_no=...`）：易支付（EasyPay）回调，内置纯 JS UTF-8 `MD5` 签名校验，验签通过后严格返回纯文本 `success`。
* **收银台回跳页**：`GET /return` 可直接填作订单的 `redirect_url` / 易支付 `return_url`。
* **可视化回调面板 + 实时日志**：访问 `GET /` 查看最近 50 条回调记录（含验签状态、订单号、金额、TxHash、原始 Headers 与 Payload），同时支持 `npx wrangler tail` 实时查看结构化 JSON 日志。
* **免费持久存储（可选 KV）**：不绑定 KV 时自动回退到 Worker 内存环形缓冲区；绑定免费 Cloudflare KV（`WEBHOOK_EVENTS`）即可跨冷启动与多节点持久保存 7 天。
* **重试 / 补发故障模拟（可选）**：开启 `ENABLE_TEST_FAULTS = "true"` 后，可在回调 URL 后附加 `?force_status=500` 验证 OpenPayGate 的指数退避重试与后台手动重放。

---

## 3 步部署并对接 `openpaygate-live`

### 第 1 步：使用 Cloudflare API Token 部署（无需 `wrangler login`）

在 Cloudflare 控制台（**My Profile → API Tokens → Create Token**）使用模板 **Edit Cloudflare Workers** 创建 Token（至少需要 `Account → Workers Scripts: Edit`；如绑定 KV 需含 `Workers KV Storage: Edit`；建议包含 `Account Settings: Read`）。

在终端注入环境变量后直接部署（Windows PowerShell）：

```powershell
cd examples/cloudflare-worker

$env:CLOUDFLARE_API_TOKEN = "<你的_CF_API_TOKEN>"
# 如果 Token 跨多个账号，或未授予 Account Settings: Read 权限，取消下一行注释：
# $env:CLOUDFLARE_ACCOUNT_ID = "<你的_ACCOUNT_ID>"

# 验证 Token 生效（无需浏览器登录）
npx wrangler whoami

# 一键部署到 Cloudflare Workers（免费版每天 10 万次请求）
npx wrangler deploy
```

> Bash / Linux / macOS 下将 `$env:CLOUDFLARE_API_TOKEN = "..."` 替换为 `export CLOUDFLARE_API_TOKEN="..."` 即可。

部署完成后会得到公网 HTTPS 地址，例如：
`https://openpaygate-webhook-demo.<your-subdomain>.workers.dev`

> **不想用 CLI？** 本示例零外部依赖，也可以直接在 Cloudflare Dashboard → Workers & Pages 创建新 Worker，将 [`src/index.js`](./src/index.js) 整段粘贴进去，并在 Worker Settings → Variables and Secrets 中添加下方密钥即可。

### 第 2 步：配置密钥（Secrets）

从你线上 `openpaygate-live` 后台（**Projects → 对应项目**）复制 `Webhook Secret`（如需测易支付则一并复制 `EasyPay Secret`）：

```bash
# 必填：与 OpenPayGate 项目中的 Webhook Secret 保持一致
npx wrangler secret put WEBHOOK_SECRET

# 可选：如测试易支付 GET 回调
npx wrangler secret put EASYPAY_SECRET

# 推荐：保护 GET / 面板与 GET /events 接口，避免外人查看回调数据
npx wrangler secret put INSPECT_TOKEN
```

#### （推荐）绑定免费 KV 持久化回调历史

如果不绑定 KV，Worker 冷启动或请求落到不同 Cloudflare 边缘节点时，网页看板可能看不到刚才那条回调（此时可用 `npx wrangler tail` 实时查看）。绑定免费 KV 只需 2 条命令：

```bash
npx wrangler kv namespace create WEBHOOK_EVENTS
```

将命令输出的 `id` 取消注释并填入 [`wrangler.toml`](./wrangler.toml) 的 `[[kv_namespaces]]` 后，重新执行一次 `npx wrangler deploy`。

### 第 3 步：在 `openpaygate-live` 后台配置回调地址

在你的 `openpaygate-live` 管理后台（**Projects → 编辑项目**）填入：

* **Webhook URL（标准 REST 回调）**：`https://<your-worker>.workers.dev/webhook`
* **易支付 `notify_url`（可选）**：`https://<your-worker>.workers.dev/easypay/notify`
* **下单 `redirect_url`（可选）**：`https://<your-worker>.workers.dev/return`

随后创建一笔小额实链测试订单完成转账，即可通过以下任一方式实时观察回调：

1. **打开可视化看板**：浏览器访问 `https://<your-worker>.workers.dev/`（如设置了 `INSPECT_TOKEN`，在页面输入框中填入即可解锁）。
2. **命令行实时流式日志**：
   ```bash
   npx wrangler tail
   ```

---

## 本地调试与单元测试

无需安装任何 npm 依赖，直接运行内置测试套件（Node.js 20+）：

```bash
cd examples/cloudflare-worker
npm test
```

本地启动 Wrangler 开发服务器：

```bash
cp .dev.vars.example .dev.vars
# 编辑 .dev.vars 填入测试密钥
npx wrangler dev
```

使用 PowerShell 或 Bash 向已部署的 Worker（或本地 `wrangler dev` 地址）发送一条带合法 `HMAC-SHA256` 签名的测试回调：

```bash
WORKER_URL="https://<your-worker>.workers.dev"
SECRET="whsec_replace_with_project_webhook_secret"
TS=$(date +%s)
BODY='{"event":"order.paid","timestamp":'"$TS"',"data":{"order_id":"ord_local_1","merchant_order_id":"ORD-1001","status":"paid","chain":"arbitrum","asset":"USDC","expected_amount":"0.1003","paid_amount":"0.1003","tx_hash":"0xdeadbeef"}}'
SIG=$(printf "%s.%s" "$TS" "$BODY" | openssl dgst -sha256 -hmac "$SECRET" | awk '{print $2}')

curl -i -X POST "$WORKER_URL/webhook" \
  -H "Content-Type: application/json" \
  -H "X-Webhook-Id: wh_local_001" \
  -H "X-Webhook-Timestamp: $TS" \
  -H "X-Webhook-Signature: $SIG" \
  -d "$BODY"
```

---

## 测试 OpenPayGate 重试与后台手动补发

1. 在 `wrangler.toml` 中将 `ENABLE_TEST_FAULTS = "true"` 并重新 `npx wrangler deploy`。
2. 在 OpenPayGate 项目 Webhook URL（或单笔订单 `notify_url`）填入：
   `https://<your-worker>.workers.dev/webhook?force_status=500`
3. 订单支付确认后，Worker 会先完成验签并记录事件，再返回 `HTTP 500`；你可以在 OpenPayGate 后台 **Webhooks（回调日志）** 中观察自动指数退避重试（`10s → 30s → 2m ...`），改回正常 URL 后点击 **重新投递（Replay）** 即可验证补发成功。

---

## 端点一览

| 方法与路径 | 用途 | 响应要求 |
| :--- | :--- | :--- |
| `POST /webhook` / `POST /` | 标准 OpenPayGate HMAC-SHA256 Webhook | 验签成功返回 `200` JSON；失败返回 `401` |
| `GET /easypay/notify` | 易支付 MD5 异步通知 | 验签成功返回 `200` 纯文本 `success`；失败返回 `401` |
| `GET /return` | 收银台支付完成回跳页 | 返回 `200` HTML 并展示所有 URL 参数与易支付回跳验签状态 |
| `GET /` | 实时回调可视化看板（Inspector UI） | 若配置 `INSPECT_TOKEN` 需输入口令解锁 |
| `GET /events` / `DELETE /events` | 查询 / 清空最近 50 条回调记录 JSON | 若配置 `INSPECT_TOKEN` 需带 `Authorization: Bearer <token>` 或 `?token=` |
| `GET /healthz` | 检查 Worker 存储模式与密钥配置状态 | 返回 `200` JSON |
