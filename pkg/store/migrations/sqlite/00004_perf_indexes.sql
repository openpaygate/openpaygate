-- +goose Up

-- Expand active fingerprint uniqueness to also reserve underpaid orders.
DROP INDEX IF EXISTS idx_orders_active_fingerprint;
CREATE UNIQUE INDEX idx_orders_active_fingerprint
    ON orders(chain, asset, receive_address, expected_amount)
    WHERE status IN ('pending', 'detected', 'confirming', 'underpaid')
      AND expected_amount IS NOT NULL;

-- Hot-path composite indexes eliminating full table scans.
CREATE INDEX IF NOT EXISTS idx_orders_tenant_status_created
    ON orders(tenant_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_orders_tenant_created
    ON orders(tenant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_orders_status_expires
    ON orders(status, expires_at);
CREATE INDEX IF NOT EXISTS idx_orders_watch_addresses
    ON orders(chain, status, grace_until, receive_address);

CREATE INDEX IF NOT EXISTS idx_tx_chain_reorg_order
    ON chain_transactions(chain, is_reorged, order_id);
CREATE INDEX IF NOT EXISTS idx_tx_tenant_unmatched
    ON chain_transactions(tenant_id, match_status, detected_at DESC);

CREATE INDEX IF NOT EXISTS idx_wallet_chain_asset_addr
    ON wallet_addresses(chain, asset, address, is_enabled);
CREATE INDEX IF NOT EXISTS idx_wallet_tenant_created
    ON wallet_addresses(tenant_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_webhook_delivering_lock
    ON webhook_deliveries(status, locked_until);
CREATE INDEX IF NOT EXISTS idx_webhook_tenant_created
    ON webhook_deliveries(tenant_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_admin_sessions_user
    ON admin_sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_admin_sessions_expires
    ON admin_sessions(expires_at);

-- +goose Down
DROP INDEX IF EXISTS idx_admin_sessions_expires;
DROP INDEX IF EXISTS idx_admin_sessions_user;
DROP INDEX IF EXISTS idx_webhook_tenant_created;
DROP INDEX IF EXISTS idx_webhook_delivering_lock;
DROP INDEX IF EXISTS idx_wallet_tenant_created;
DROP INDEX IF EXISTS idx_wallet_chain_asset_addr;
DROP INDEX IF EXISTS idx_tx_tenant_unmatched;
DROP INDEX IF EXISTS idx_tx_chain_reorg_order;
DROP INDEX IF EXISTS idx_orders_watch_addresses;
DROP INDEX IF EXISTS idx_orders_status_expires;
DROP INDEX IF EXISTS idx_orders_tenant_created;
DROP INDEX IF EXISTS idx_orders_tenant_status_created;
