# OpenPayGate Live Mainnet Deployment (Free RPC + Cloudflare Tunnel)

开箱即用的轻量级真实主网部署模板，面向 **1C1G VPS**（支持与 `deploy/demo/` 同机零端口冲突共存）与 **免费 RPC 节点**（跨厂商免费 Key 主力 + PublicNode 兜底）。

- **极简启动 + 后台热配**：`.env` 仅需填 **3 个必填项**即可拉起容器；公链启停、RPC 切换与连通性测试、确认数/扫块跨度、汇率加点、Telegram 告警全部在 `/admin` 后台热修改，无需改代码或重启容器。
- 仅包含 `openpaygate`（`128m` 内存上限，`DEMO_MODE=false`，`DEPLOYMENT_MODE=self_hosted`）与 `cloudflared`（`64m` 内存上限），**零宿主机端口暴露**（不占用 `80/443`）。
- 内置 **空闲降频**（默认活跃 `4s` / 空闲 `15s`，新订单激活时 `0ms` 即时唤醒）与默认 `80` 块扫块窗口，可节省 **70%+** 免费 RPC 额度并避免撞上免费节点 `100` 块上限。

---

## 3 步快速上线

### 第 1 步：配置极简 `.env`

1. 在 **Cloudflare Zero Trust → Networks → Tunnels** 创建 Tunnel，复制 Token，并添加 Public Hostname：
   - Domain：`pay.yourdomain.com`（与 `.env` 中 `APP_DOMAIN` 一致）
   - Service：`HTTP` → `openpaygate:8080`
2. 初始化环境变量：

```bash
cd deploy/live
cp .env.example .env
sed -i "s/REPLACE_WITH_64_HEX_CHARS/$(openssl rand -hex 32)/" .env
nano .env
```

只需填写 3 个必填项即可启动：
- `APP_DOMAIN`
- `APP_MASTER_KEY`（已自动生成，请妥善备份）
- `CLOUDFLARE_TUNNEL_TOKEN`

> 如希望外部脚本巡检 `/metrics`，可顺手取消注释并填写 `METRICS_TOKEN`；RPC 节点既可在 `.env` 中预填，也可以启动后直接在 `/admin` 后台配置并热测试。

### 第 2 步：拉取镜像并启动

```bash
docker compose -f docker-compose.tunnel.yml pull
docker compose -f docker-compose.tunnel.yml up -d
docker compose -f docker-compose.tunnel.yml ps
```

### 第 3 步：后台初始化、配链与小额验单

1. 访问 `https://<APP_DOMAIN>/admin`，完成**首次管理员初始化**（创建首个管理员账号并设置强密码），随后在「安全与 2FA」中开启 **TOTP 2FA**。
2. 进入 **公链配置（Chains）**，启用 **Polygon PoS** 与 **Base** 并填入跨厂商免费 RPC（逗号分隔多个地址自动故障转移）：
   - **Polygon PoS**：`https://lb.drpc.org/ogrpc?network=polygon&dkey=<DRPC_KEY>,https://polygon-bor-rpc.publicnode.com`
   - **Base**：`https://base-mainnet.core.chainstack.com/<CHAINSTACK_KEY>,https://base-rpc.publicnode.com`
   - 分别点击 **测试 RPC** 确认通过并保存，回到概览确认 `polygon`、`base` 状态为 `healthy` 且 `lag_blocks` 为 `0`。
3. （可选）进入 **系统设置（Settings）** 配置汇率策略与 Telegram 到账告警并点击测试。
4. 创建项目并添加你的 **只读收款钱包地址**（Polygon `USDT0`/`USDC`、Base `USDC`），发起一笔小额测试订单（如 `0.1 USDC/USDT`）完成真实转账，验证状态自动流转 `confirming` → `paid` 且 Webhook / Telegram 通知正常送达。

---

## 运维保障

### 1. SQLite WAL 定时在线备份

推荐使用 SQLite `.backup` 进行一致性热备（避免直接 `cp` 正在写入的 WAL 文件导致损坏），并加入 `crontab -e`（例如每天凌晨 3 点备份并保留最近 14 天）：

```bash
# 手动执行一次热备测试（注意：WAL 模式需读写挂载 /data 以协调 -shm 锁，切勿加 :ro）
mkdir -p /var/backups/openpaygate-live
docker run --rm \
  -v openpaygate-live_live_data:/data \
  -v /var/backups/openpaygate-live:/backup \
  keinos/sqlite3:latest \
  sqlite3 /data/openpaygate.db ".backup '/backup/openpaygate-$(date +%F).db'"
```

`crontab -e` 示例：

```cron
0 3 * * * docker run --rm -v openpaygate-live_live_data:/data -v /var/backups/openpaygate-live:/backup keinos/sqlite3:latest sqlite3 /data/openpaygate.db ".backup '/backup/openpaygate-$(date +\%F).db'" && find /var/backups/openpaygate-live -name 'openpaygate-*.db' -mtime +14 -delete
```

> 切记将 `deploy/live/.env` 中的 `APP_MASTER_KEY` 离线备份，否则即使有 SQLite 备份也无法解密已加密的 API/Webhook 密钥。

### 2. 基于 `/metrics` 的分链扫块滞后巡检

通过 `openpaygate_scanner_lag_blocks` 指标即可巡检各链扫块是否落后：

```bash
# 方式 A：在配置了 METRICS_TOKEN 后，从外部或本机通过 HTTPS 查询
curl -fsS -H "Authorization: Bearer ${METRICS_TOKEN}" "https://${APP_DOMAIN}/metrics" \
  | grep -E '^openpaygate_scanner_(lag_blocks|errors_total)'

# 方式 B：未配置 METRICS_TOKEN 时，在 VPS 本机通过共享网络命名空间查询（openpaygate 为 distroless 镜像，无 shell/wget）
docker run --rm \
  --network "container:$(docker compose -f deploy/live/docker-compose.tunnel.yml ps -q openpaygate)" \
  curlimages/curl:latest -fsS http://127.0.0.1:8080/metrics \
  | grep -E '^openpaygate_scanner_(lag_blocks|errors_total)'
```

分链阈值告警巡检脚本（Base 出块 200ms 阈值放宽至 `250` 块约 50 秒，Polygon 及其他链阈值 `50` 块，避免误报；可接入 cron 或 Uptime Kuma）：

```bash
curl -fsS -H "Authorization: Bearer ${METRICS_TOKEN}" "https://${APP_DOMAIN}/metrics" | awk '
/^openpaygate_scanner_lag_blocks\{/ {
  chain = ""
  if (match($0, /chain="[^"]+"/)) {
    chain = substr($0, RSTART+7, RLENGTH-8)
  }
  lag = $NF + 0
  limit = (chain == "base") ? 250 : 50
  if (lag > limit) {
    printf "ALERT: OpenPayGate scanner lag on %s is %d blocks (limit %d)\n", chain, lag, limit
    alert = 1
  }
}
END { exit alert ? 1 : 0 }
'
```
