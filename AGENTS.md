# AGENTS.md — OpenPayGate (Public Open-Core CE)

This file defines non-negotiable architectural boundaries, engineering invariants, and anti-drift rules for AI coding assistants and contributors working in this repository.

## 1. Repository Positioning & Visibility

- **Visibility**: `PUBLIC OPEN-SOURCE` (`AGPL-3.0`).
- **Product Scope**: **OpenPayGate Community Edition (CE)** — a 100% non-custodial, single-tenant, self-hosted multi-chain stablecoin payment gateway compiled as a single static binary (`CGO_ENABLED=0`) with embedded Vite SPA.
- **Strict Public Boundary**:
  - Keep this repository focused on single-tenant self-hosted simplicity and a clean, reusable core payment engine.
  - **NEVER** add commercial SaaS billing, subscription plans, multi-tenant public signup/RBAC, private pricing, private repository names, or internal hosted-service configurations to this repository.
  - Maintain 100% backward compatibility with `DEPLOYMENT_MODE=self_hosted` and `deploy/live/` (1C1G VPS + SQLite WAL + Cloudflare Tunnel).

## 2. Core Product & Security Red Lines

1. **100% Non-Custodial**: Watch-only public addresses / xPub only. Never generate custody wallets, store private keys, build fund-sweeping logic, or integrate fiat custody/exchange.
2. **Zero Transaction Commission**: Never add percentage-based fee skimming or transaction cuts.
3. **Security Baselines (Do Not Weaken)**:
   - Outbound HTTP (Webhooks & RPC probes) must use the SSRF-hardened `DialContext` client (blocks private/loopback/link-local IPv4/IPv6, disables redirects).
   - Secrets (`api_secret`, `webhook_secret`, `easypay_secret`, RPC API keys, Telegram tokens, TOTP secrets) must remain AES-GCM encrypted at rest via `APP_MASTER_KEY`.
   - Preserve double-spend defense (`HasChainTransaction` short-circuit + `ON CONFLICT` order binding guard), reorg rollback, and `ValidateTolerance` (underpaid tolerance strictly forbidden in `fingerprint` mode).
   - Never hardcode token contract addresses or decimals outside the chain registry.

## 3. Open-Core Package Architecture (Engine vs. Self-Hosted Glue)

To allow clean Go module reuse without fork/merge drift, core engine packages and single-tenant self-hosted glue follow strict separation (target migration in `v0.2.0`):

- **Reusable Core Engine (`pkg/`)**:
  - `pkg/domain`: Core domain models, order state machine, errors, and port interfaces (`Store`, `TxStore`, `ChainScanner`, `TransferHandler`, `RateProvider`, `Locker`, `QuotaGuard`).
  - `pkg/chain`: Chain/token registry, address normalization, `SyncChainRegistry`.
  - `pkg/order`: Order creation, idempotency, amount fingerprint allocation, `MemoryLocker`.
  - `pkg/settlement`: Transfer ingestion, confirmation advancement, reorg handling, orphan binding, expiry sweep.
  - `pkg/scanner`: EVM/Tron/Solana scanners, `Manager`, `RPCClient`, `BuildChainScanner`, `SeedChainConfigs`.
  - `pkg/webhook`: Transactional Outbox dispatcher.
  - `pkg/rate`, `pkg/security`, `pkg/events`, `pkg/metrics`, `pkg/notify`, `pkg/store/sqlite`, `pkg/api/v1`, `pkg/api/easypay`, `pkg/api/httputil`, `pkg/api/middleware` (trusted-proxy RealIP extraction & bounded `RateLimiter`).
- **Self-Hosted CE Glue (`internal/` & `cmd/server/`)**:
  - `internal/api/admin`: Single-tenant admin console API (`tenant_id = "default"`).
  - `internal/api/demo`: Public sandbox / demo mode handlers.
  - `cmd/server/`: CE binary entrypoint wiring `MemoryLocker`, `NoopQuotaGuard`, and single-tenant admin.
- **Hard Import Laws**:
  - Unidirectional dependency: `domain` has zero upward dependencies; never introduce `scanner <-> order` circular dependencies.
  - `pkg/` **MUST NEVER** import `internal/`, `cmd/`, or `web/`.
  - `web/embed.go` embeds git-ignored `web/dist/`; external Go module consumers must never be forced to import `web/`.
  - Keep `tenant_id` columns and tenant-scoped composite indexes intact across core database tables and `domain.TxStore` methods (CE uses `"default"`).

## 4. Mandatory Engineering Invariants (Core Engine Contracts)

When refactoring into `pkg/` or modifying core packages, strictly enforce these 15 invariants:

1. **Shared SQLite Pool & Atomic Raw Transaction Escape Hatch**:
   - `store/sqlite` must keep single-writer (`MaxOpenConns(1)`) + read-pool separation intact, expose `WriteDB() *sql.DB`, `ReadDB() *sql.DB`, and `RunInRawTx(ctx, func(ctx, tx domain.TxStore, sqlTx *sql.Tx) error)`, and implement an optional `RawTxProvider` (`SQLTx() *sql.Tx`) on transaction stores so embedders share one connection pool and atomic transaction boundary without `SQLITE_BUSY`, partial writes, or leaking `*sql.Tx` into `pkg/domain`.
2. **Stateless Goose Migrations**:
   - Use `goose.NewProvider(goose.DialectSQLite3, db, fsys, ...)` instead of package-global `goose.SetBaseFS` / `goose.SetDialect`, avoiding global state races across tests and layered migration tables.
3. **Order Idempotency Before Quota, Creation-Only Gating & Explicit Domain Errors**:
   - In `order.Service.CreateOrder`, resolve `IdempotencyKey` hits **before** calling `QuotaGuard.AllowCreateOrder`. Quota checks must gate **new order creation only** — never block on-chain settlement or webhook delivery for already-created/paid orders, and never debit usage before persistence/settlement succeeds.
   - Enforce `QuotaGuard` and optional `ChainAccessChecker(ctx, tenantID, chainID)` inside `order.Service` (and channel listing) so all entrypoints (`v1`, `easypay`, checkout selection) share identical access and active-order concurrency controls with zero bypass paths.
   - Define explicit sentinel errors `ErrQuotaExceeded` (HTTP `402` or `429`) and `ErrTenantSuspended` (HTTP `403`) in `domain/errors.go`, and map them cleanly in both `v1` and `easypay` handlers (never leak as HTTP `500`).
4. **Tenant Context Propagation & Structured Alert Events**:
   - Propagate `tenantID` on `context.Context` (`domain.WithTenantID`) before invoking `RateProvider.GetUSDPerFiat` so custom providers can apply scoped rate rules without breaking the interface signature.
   - Use structured `AlertEvent{TenantID, ProjectID, OrderID, EventType, Title, Body}` in `settlement.Service` instead of untyped `(title, body string)` callbacks so alerts never lose scoping metadata.
5. **Wallet Deletion Active-Window Guard**:
   - Refuse deleting a wallet address if any active order (`pending`, `detected`, `confirming`, `underpaid`) or expired order still within `grace_until` references that `(chain, asset, address)`, preventing fingerprint collisions or orphaned matching windows.
6. **Bounded API Auth Cache & Cache Invalidation**:
   - `api/v1` project auth caching must use a bounded LRU (not clear-all map resets), expose `InvalidateProjectCache(apiKey)` for immediate key rotation/revocation, and support an optional `TenantStatusChecker` hook (default allow-all in CE).
7. **Fair Webhook Dispatching & Event Filtering**:
   - `webhook.Dispatcher` must support an optional per-tenant concurrency cap (`WithPerTenantConcurrency(limit)`, default `0` unlimited in CE) and an optional `DeliveryPolicy` hook so slow or failing endpoints cannot cause global head-of-line blocking.
   - `Project` should support optional subscribed webhook event filtering (backward-compatible default in CE) so high-volume callers can opt out of noisy `order.expired` / `order.detected` deliveries.
8. **Per-Event Fault Isolation in Settlement (Anti-Poison-Pill)**:
   - `settlement.Service` (`HandleTransferEvents` and `AdvanceConfirmations`) must isolate per-event/per-order business errors (e.g., `ErrOptimisticLock`, `ErrInvalidTransition`, missing project) via per-item `RunInTx` boundaries (dialect-agnostic across SQLite WAL and PostgreSQL): log and alert on isolated business anomalies without stalling the chain scanner cursor for other orders. Only abort cursor advancement on systemic infrastructure/DB failures.
9. **Database-Agnostic Atomic Post-Settlement Hook**:
   - `settlement.Service` must expose an optional same-transaction hook `OnOrderSettledTx(ctx context.Context, tx domain.TxStore, o *domain.Order, source domain.SettlementSource) error` (`source`: `onchain` | `manual_mark_paid` | `manual_bind`) triggered when an order transitions to `paid`/`overpaid`, enabling atomic internal side effects without relying on loopback HTTP webhooks blocked by SSRF policy or leaking `*sql.Tx` into `pkg/domain` (embedders needing raw SQL access may type-assert `tx` against `RawTxProvider`).
10. **Dynamic Checkout Base URL Resolution**:
    - `api/v1` and `api/easypay` must accept an optional `CheckoutBaseURLResolver func(ctx context.Context, proj *domain.Project) string` (defaulting to static `appBaseURL` in CE) instead of hardcoding a single checkout host.
11. **Project-Scoped Order Filtering**:
    - `domain.OrderFilter` must support `ProjectID` filtering (alongside `Status`, `Query`, `Limit`, `Offset`) in store queries and indexes.
12. **Versioned AES-GCM Keyring for Master Key Rotation**:
    - `pkg/security` encryption must support backward-compatible versioned keyrings (decrypting legacy unprefixed `base64(nonce||ct)` with the primary/legacy key, while allowing version-prefixed ciphertexts such as `k2:<base64>`) so operators can rotate `APP_MASTER_KEY` without downtime.
13. **Reusable Edge Security Middleware**:
    - Export `safeTrustedProxyRealIP` (rightmost non-trusted proxy IP extraction) and bounded-memory `RateLimiter` under `pkg/api/middleware` (or `pkg/api/httputil`) so downstream consumers never fork or duplicate IP-spoofing defenses.
14. **Active Scanner Reorg Lookback, Sliding Overlap & Bounded Caches**:
    - `scanner.Manager` must enforce `ReorgLookbackBlocks` on cold start / chain hot-reload and retain a small sliding overlap window (e.g., 2–6 blocks) on active scans (relying on `HasChainTransaction` idempotency) so load-balanced RPC indexing lag, shallow reorgs, or idle-to-active transitions never skip deposits.
    - Replace clear-all scanner maps (`tron.lastSeenTS`, `solana.ataCache`) with bounded LRU caches to avoid rescan storms.
15. **Optimistic Lock HTTP Mapping & Bounded TOTP Replay Guard**:
    - Map `domain.ErrOptimisticLock` to HTTP `409 Conflict` in `api/v1` `handleDomainError` (never return `500` during concurrent checkout channel selection or order expiry races).
    - Bound `pkg/security.TOTPReplayGuard` with TTL eviction (e.g., >5 min) and a maximum entry cap to prevent unbounded memory growth.

## 5. Licensing & Contribution Guardrails

- This repository is licensed under **AGPL-3.0** (with explicit clarification that external systems integrating via HTTP API / Webhook / EasyPay do not trigger AGPL copyleft).
- Before merging any external third-party PR that modifies core engine code (`pkg/` or `internal/{domain,order,settlement,scanner,store,webhook,security}`), verify contributor licensing / CLA coverage is in place.

## 6. Verification & Hygiene Checklist

Before committing or tagging a release:

1. Run `go test ./...` and `go vet ./...` — all unit and E2E tests must pass.
2. Verify `CGO_ENABLED=0 go build ./cmd/server` succeeds cleanly.
3. If `web/` was modified, run `cd web && npm run build` and verify zero TypeScript/Vite errors.
4. Never commit `.env`, `*.db*`, `go.work`, `go.work.sum`, or any private keys/tokens.
