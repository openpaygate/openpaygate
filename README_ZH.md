<p align="center">
  <img src="./docs/images/openpaygate-logo-rounded.svg" alt="OpenPayGate Logo" width="84" height="84" />
</p>

<h1 align="center">OpenPayGate</h1>

<p align="center">
  <strong>开源、自托管、100% 非托管多链稳定币（USDT / USDC）支付网关</strong><br/>
  0% 交易抽成 · 永不触碰私钥 · 单二进制 + SQLite · 1 条命令 Docker 部署
</p>

<p align="center">
  <a href="https://demo-openpaygate.web3libs.cn.eu.org"><strong>在线体验 Live Demo</strong></a> ·
  <a href="https://openpaygate.github.io/zh/">官方网站</a> ·
  <a href="https://openpaygate.github.io/llms.txt">llms.txt</a> ·
  <a href="./README.md">English</a> | 简体中文
</p>

---

## 界面预览

<table>
  <tr>
    <td align="center" width="50%">
      <strong>多链托管收银台（SSE 实时监听 + 钱包直连）</strong><br/>
      <img src="./docs/images/checkout.png" alt="OpenPayGate 托管收银台" width="100%" />
    </td>
    <td align="center" width="50%">
      <strong>管理后台与公链扫块健康监控</strong><br/>
      <img src="./docs/images/admin-overview.png" alt="OpenPayGate 管理后台" width="100%" />
    </td>
  </tr>
</table>

---

## 为什么选择 OpenPayGate？

资金**直接从付款人钱包进入你自己的钱包地址**。OpenPayGate 不生成托管钱包、不保存任何私钥、不做资金归集、不收取任何比例抽成。

| 特性 | OpenPayGate（开源） | 独角支付（闭源） | NOWPayments（托管） | BTCPay Server |
| :--- | :--- | :--- | :--- | :--- |
| **托管模式** | 100% 非托管直达 | 非托管 | 托管（0.5%+ 抽成） | 非托管 |
| **交易手续费** | **0%** | 0%（付费 SaaS / 自托管月付） | 0.5% – 1% | 0% |
| **多链 USDT/USDC** | Tron、Solana、BSC、Base、Ethereum、Polygon、Arbitrum | 支持 | 支持 | 偏重 BTC/闪电网络 |
| **部署门槛** | 单 Go 二进制 + SQLite（`1C1G VPS` 流畅运行） | 闭源付费 | 仅 SaaS | 需重型全节点 |
| **防分叉与错转兜底** | 内置 Reorg 回滚保护 + 孤儿交易一键补单 | 部分支持 | 托管处理 | 内置（BTC） |
| **易支付（EasyPay）兼容** | 原生支持（`/easypay/submit.php` & `mapi.php`） | 支持 | 不支持 | 不支持 |
| **本地沙盒/水龙头** | Foundry Anvil（`:8545`）+ Web 水龙头（`:8546`） | 无 | 沙盒 API | Regtest |

---

## 文档导航

* **[生产部署与运维手册（中文）](./docs/DEPLOYMENT_ZH.md)** · [English](./docs/DEPLOYMENT.md) — 预构建镜像一键部署、Caddy 自动 HTTPS + SSE、密码重置、2FA、汇率加点与备份
* **[易支付（EasyPay）接入指南（中文）](./docs/EASYPAY_ZH.md)** · [English](./docs/EASYPAY.md) — 独角数卡 / V2Board / XBoard 零改动对接配置
* **[REST API 与 Webhook 文档](./docs/API.md)** · **[OpenAPI 3.1 规范](./docs/openapi.yaml)** — HMAC-SHA256 签名算法、下单/查单接口、SSE 推送、Webhook 验签与指数退避重试
* **[生态插件与零依赖 SDK 示例](./examples/)** — [WooCommerce 插件](./examples/woocommerce-openpaygate/) · [Telegram Bot](./examples/telegram-bot/) · [Cloudflare Worker](./examples/cloudflare-worker/) · [Node.js](./examples/nodejs/index.mjs) · [Python](./examples/python/client.py) · [Go](./examples/go/main.go) · [PHP](./examples/php/client.php)
* **[安全披露策略](./SECURITY.md)** · **[贡献指南](./CONTRIBUTING.md)** · **[更新日志](./CHANGELOG.md)** · **[技术架构设计文档](./docs/architecture/OpenPayGate_项目立项与技术开发架构文档_v1.1.md)**

---

## 3 分钟本地沙盒体验（基于 Foundry Anvil 真实本地 EVM 链）

> **不想在本地启动 Docker？** 直接访问官方 **[在线 Live Demo 沙盒](https://demo-openpaygate.web3libs.cn.eu.org)**（免钱包、免登录、内置真实 Foundry Anvil 私有链与 Webhook 实时验签，每 6 小时自动重置）。

想在本地零成本完整体验 **下单 → 真实 ERC-20 转账（水龙头或 MetaMask 钱包直连）→ 收银台 SSE 实时跳绿 → 真 Reorg 回滚 → Webhook 回调**？

`docker-compose.test.yml` 内置了 **Foundry `anvil`** 本地真实 EVM 节点（`:8545`，Chain ID `8453`），启动时会自动将 [MockERC20.sol](./sandbox/src/MockERC20.sol) 注入到真实的 Base USDC / BSC USDT 合约地址并铸造 100 万测试币，同时启动可视化 Web 水龙头（`:8546`）：

```bash
git clone https://github.com/openpaygate/openpaygate.git
cd openpaygate
docker compose -f docker-compose.test.yml up dev
```

1. 打开 **`http://localhost:8080/admin`** 完成初始化，创建项目，并添加一个观察钱包（例如选择 `base` / `USDC`，填入任意 `0x...` 地址如 `0x1111111111111111111111111111111111111111`）。
2. 在后台点击 **创建测试订单**，打开生成的收银台链接。
3. 任选以下一种方式付款：
   * **一键 Web 水龙头**：打开 **`http://localhost:8546`**，粘贴收银台地址和含指纹精确金额，点击 **Broadcast ERC-20 Transfer**，再点击 **Mine 20 Blocks** 加速确认。
   * **真实 MetaMask / OKX 钱包直连**：在钱包中添加自定义网络（`RPC: http://localhost:8545`，`Chain ID: 8453`），导入 `:8546` 页面显示的 Anvil 预充值测试私钥，即可直接在收银台点击 **连接钱包支付** 弹窗签名！
4. 观察收银台页面通过 SSE 实时变为“支付已完成”！你也可以在 `:8546` 点击 **Trigger Real Reorg (`evm_revert`)** 测试真实链重组回滚保护。

---

## 快速部署（Docker Compose，默认预构建镜像）

`docker-compose.yml` 默认直接拉取多架构预构建镜像（`1C1G VPS` 免编译），并内置可选的 Caddy 自动 HTTPS 模板：

```bash
git clone https://github.com/openpaygate/openpaygate.git
cd openpaygate
cp .env.example .env
# 1. 生成主密钥：docker compose run --rm openpaygate gen-key
#    填入 .env 的 APP_MASTER_KEY，并设置 APP_BASE_URL（如 https://pay.yourdomain.com）
# 2. 启动服务（如希望自带 Caddy 自动 HTTPS + 关闭 SSE 缓冲，加 --profile caddy）：
docker compose up -d
# 或一键自带 HTTPS：
# docker compose --profile caddy up -d
```

1. 访问 `http://localhost:8080/admin`（或你的域名 `/admin`）完成**首次管理员初始化**（支持中英双语切换与 TOTP 2FA）。
2. 创建一个**项目（Project）**，妥善保存 `api_key`、`api_secret`、`webhook_secret`（如勾选易支付则同步保存 `easypay_secret`；遗忘可随时在后台轮换）。
3. 添加你的**只读收款公钥地址**（支持 Tron `USDT`、Solana `USDC`/`USDT`、BSC `USDT`/`USDC`、Base `USDC`、Ethereum / Polygon / Arbitrum `USDT`/`USDC`）。
4. 正式上线前请阅读 [生产部署与运维手册（中文）](./docs/DEPLOYMENT_ZH.md)，按需配置 `RATE_MARKUP_BPS` / `RATE_FIXED_OVERRIDES` 汇率策略、`TRON_API_KEY` 与定时备份。

> **通过纯 HTTP（如 `http://<VPS-IP>:8080/admin`）先试用？** 请确保 `.env` 中 `SESSION_COOKIE_SECURE=false`；配置好 HTTPS 后再改回 `true`。

---

## 本地源码开发

```bash
# 1. 构建内嵌前端 SPA
cd web && npm install && npm run build && cd ..

# 2. 运行 Go 单元测试与 E2E Reorg/Outbox 测试
go test -v ./...

# 3. 编译纯 Go 静态单二进制（启动时自动读取当前目录的 .env）
CGO_ENABLED=0 go build -o openpaygate ./cmd/server
cp .env.example .env
./openpaygate serve
```

---

## 支持的公链与默认确认数

OpenPayGate 开箱原生支持 **7 条公链（共 12 个稳定币合约）**，默认确认块数与防分叉回溯深度定义于 [pkg/chain/registry.go](./pkg/chain/registry.go)：

| 公链 | 代币标准 | 支持稳定币 | 默认确认数 | Reorg 回溯深度 |
| :--- | :--- | :--- | :---: | :---: |
| **Tron** | TRC-20 | `USDT` | 19 块 | 20 块 |
| **Solana** | SPL | `USDC`, `USDT` | 32 块（finalized） | 64 块 |
| **BNB Smart Chain** | BEP-20 (`56`) | `USDT`, `USDC` | 15 块 | 20 块 |
| **Base** | ERC-20 (`8453`) | `USDC` | 20 块 | 30 块 |
| **Ethereum** | ERC-20 (`1`) | `USDT`, `USDC` | 12 块 | 12 块 |
| **Polygon PoS** | ERC-20 (`137`) | `USDC`, `USDT0` (`USDT`) | 20 块 | 64 块 |
| **Arbitrum One** | ERC-20 (`42161`) | `USDC`, `USDT0` (`USDT`) | 12 块 | 20 块 |

---

## 真实收款场景高频问答

* **客户从 Binance / OKX 交易所提币被扣了 1 USDT 手续费，实到金额少了一点怎么办？**
  托管收银台会在显眼位置提示付款人**务必保证实际到账金额与页面金额（含小数尾数）完全一致**，建议优先使用自托管钱包直连转账，或从交易所提币时手动加上提币手续费。即便客户仍少转了手续费，该笔链上入账也会被系统完整捕获到后台「**孤儿交易台账**」中，管理员核对链上哈希后可一键绑定到原订单并补发回调。
* **如果某些钱包或交易所不支持 4 位小数精度怎么办？**
  金额指纹默认分配 4 位小数尾数（`0.0001`–`0.9999`），主流钱包（MetaMask、OKX Wallet、TronLink、Trust Wallet、Phantom）及主流交易所提币均支持。若发生截断导致金额不完全匹配，入账同样不会丢失，会自动进入孤儿交易台账供一键补单。

---

## 公开路线图（Roadmap）

* **`v0.1.x`（当前版本）**：7 条链 / 12 种稳定币合约、纯 Go 单二进制 + SQLite WAL、防分叉回滚、孤儿补单、CSV 财务对账导出、Prometheus `/metrics`、OpenAPI 3.1 规范、原生兼容易支付、WooCommerce 插件与 Telegram Bot 模板、Foundry Anvil 本地沙盒。
* **`v0.2`（规划中）**：支持 PostgreSQL 16+ 与 Redis 存储后端、xPub HD 独立子地址派生。
* **`v0.3`（规划中）**：WHMCS 插件、多币种财务对账报表、更多 L2 与稳定币网络支持。

---

## 开源协议（AGPL-3.0）与商业授权

本项目采用 **AGPL-3.0** 协议开源，详见 [LICENSE](./LICENSE)。

* **商业网站/SaaS/机器人通过 REST API、Webhook 或易支付协议接入 OpenPayGate，需要开源我自己的业务代码吗？**
  **不需要。** 通过 HTTP API 调用或接收 Webhook 不构成衍生作品，不触发 AGPL 传染。只有当你修改并分发/对外托管 OpenPayGate 服务端程序本身时，才需要遵循 AGPL-3.0 开源你的修改。
* **商业授权与企业级支持**：
  如需去除 AGPL-3.0 限制进行闭源二次开发/白标嵌入，或需要企业级定制部署与技术支持，欢迎前往 [GitHub Discussions](https://github.com/openpaygate/openpaygate/discussions) 联系我们。

## 免责声明

OpenPayGate 仅为开源区块链事件监听与通知软件，不托管用户资金、不处理法币结算、不构成资金传输服务。使用者需自行确保符合所在司法管辖区的法律法规。
