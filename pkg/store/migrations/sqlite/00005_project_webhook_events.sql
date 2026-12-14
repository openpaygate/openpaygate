-- +goose Up
ALTER TABLE projects ADD COLUMN webhook_events TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_orders_tenant_project_created
    ON orders(tenant_id, project_id, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_orders_tenant_project_created;
