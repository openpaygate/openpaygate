-- +goose Up
-- 1. Tenants (self_hosted defaults to id='default')
CREATE TABLE tenants (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    plan TEXT NOT NULL DEFAULT 'self_hosted',
    status TEXT NOT NULL DEFAULT 'active',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO tenants (id, name, plan, status)
VALUES ('default', 'Default Self-Hosted Tenant', 'self_hosted', 'active');

-- 2. Merchant projects
CREATE TABLE projects (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT 'default',
    name TEXT NOT NULL,
    api_key TEXT NOT NULL UNIQUE,
    api_secret_enc TEXT NOT NULL,
    webhook_url TEXT,
    webhook_secret_enc TEXT,
    easypay_enabled BOOLEAN NOT NULL DEFAULT 0,
    easypay_secret_enc TEXT,
    underpaid_tolerance_bps INTEGER NOT NULL DEFAULT 0,
    order_ttl_seconds INTEGER NOT NULL DEFAULT 1800,
    grace_period_seconds INTEGER NOT NULL DEFAULT 1800,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (tenant_id) REFERENCES tenants(id)
);

-- 3. Non-custodial watch-only wallet addresses (public address or xPub only)
CREATE TABLE wallet_addresses (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT 'default',
    project_id TEXT NOT NULL,
    chain TEXT NOT NULL,
    asset TEXT NOT NULL,
    address TEXT NOT NULL,
    mode TEXT NOT NULL DEFAULT 'fingerprint',
    next_derivation_index INTEGER NOT NULL DEFAULT 0,
    is_enabled BOOLEAN NOT NULL DEFAULT 1,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (project_id) REFERENCES projects(id)
);
CREATE INDEX idx_wallet_project_chain ON wallet_addresses(project_id, chain, asset, is_enabled);

-- 4. Orders
CREATE TABLE orders (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT 'default',
    project_id TEXT NOT NULL,
    merchant_order_id TEXT NOT NULL,
    idempotency_key TEXT,
    checkout_token TEXT NOT NULL UNIQUE,
    fiat_currency TEXT NOT NULL,
    fiat_amount TEXT NOT NULL,
    locked_rate TEXT NOT NULL,
    chain TEXT,
    asset TEXT,
    receive_address TEXT,
    expected_amount TEXT,
    paid_amount TEXT NOT NULL DEFAULT '0',
    required_confirmations INTEGER NOT NULL DEFAULT 0,
    redirect_url TEXT,
    notify_url TEXT,
    metadata_json TEXT,
    status TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    expires_at TIMESTAMP NOT NULL,
    grace_until TIMESTAMP NOT NULL,
    paid_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(project_id, merchant_order_id),
    FOREIGN KEY (project_id) REFERENCES projects(id)
);
CREATE INDEX idx_orders_active_match ON orders(chain, asset, receive_address, status);
CREATE UNIQUE INDEX idx_orders_idempotency
    ON orders(project_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key != '';
CREATE UNIQUE INDEX idx_orders_active_fingerprint
    ON orders(chain, asset, receive_address, expected_amount)
    WHERE status IN ('pending', 'detected', 'confirming')
      AND chain IS NOT NULL AND chain != ''
      AND receive_address IS NOT NULL AND receive_address != ''
      AND expected_amount IS NOT NULL AND expected_amount != '';

-- 5. On-chain transactions (supports orphan/unmatched transfers and multi-tx top-ups)
CREATE TABLE chain_transactions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT 'default',
    project_id TEXT,
    order_id TEXT,
    match_status TEXT NOT NULL DEFAULT 'matched',
    chain TEXT NOT NULL,
    asset TEXT NOT NULL,
    tx_hash TEXT NOT NULL,
    log_index INTEGER NOT NULL DEFAULT 0,
    block_number INTEGER NOT NULL,
    block_hash TEXT NOT NULL,
    from_address TEXT NOT NULL,
    to_address TEXT NOT NULL,
    amount TEXT NOT NULL,
    confirmations INTEGER NOT NULL DEFAULT 0,
    is_reorged BOOLEAN NOT NULL DEFAULT 0,
    detected_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(chain, tx_hash, log_index)
);
CREATE INDEX idx_tx_order_id ON chain_transactions(order_id);
CREATE INDEX idx_tx_unmatched ON chain_transactions(project_id, match_status, detected_at);

-- 6. Scanner cursors
CREATE TABLE scanner_cursors (
    chain TEXT PRIMARY KEY,
    last_scanned_block INTEGER NOT NULL,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- 7. Webhook deliveries (Transactional Outbox)
CREATE TABLE webhook_deliveries (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT 'default',
    order_id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    target_url TEXT NOT NULL,
    payload TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempt_count INTEGER NOT NULL DEFAULT 0,
    locked_until TIMESTAMP,
    next_retry_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_http_status INTEGER,
    last_error TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_webhook_retry ON webhook_deliveries(status, next_retry_at);

-- 8. Admin users & HttpOnly DB-backed sessions (with CSRF token)
CREATE TABLE admin_users (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    totp_secret_enc TEXT,
    totp_enabled BOOLEAN NOT NULL DEFAULT 0,
    must_change_password BOOLEAN NOT NULL DEFAULT 1,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE admin_sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    csrf_token TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES admin_users(id) ON DELETE CASCADE
);
CREATE INDEX idx_admin_sessions_expires ON admin_sessions(expires_at);

-- +goose Down
DROP TABLE IF EXISTS admin_sessions;
DROP TABLE IF EXISTS admin_users;
DROP TABLE IF EXISTS webhook_deliveries;
DROP TABLE IF EXISTS scanner_cursors;
DROP TABLE IF EXISTS chain_transactions;
DROP TABLE IF EXISTS orders;
DROP TABLE IF EXISTS wallet_addresses;
DROP TABLE IF EXISTS projects;
DROP TABLE IF EXISTS tenants;
