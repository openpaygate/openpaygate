-- +goose Up
CREATE TABLE chain_configs (
    chain_id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    family TEXT NOT NULL,
    token_standard TEXT NOT NULL DEFAULT '',
    evm_chain_id INTEGER NOT NULL DEFAULT 0,
    explorer_tx_base_url TEXT NOT NULL DEFAULT '',
    explorer_token_base_url TEXT NOT NULL DEFAULT '',
    rpc_urls_json TEXT NOT NULL DEFAULT '[]',
    api_key_enc TEXT,
    required_confirmations INTEGER NOT NULL DEFAULT 15,
    reorg_lookback_blocks INTEGER NOT NULL DEFAULT 20,
    max_scan_block_range INTEGER NOT NULL DEFAULT 200,
    is_enabled BOOLEAN NOT NULL DEFAULT 0,
    sort_order INTEGER NOT NULL DEFAULT 0,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE token_configs (
    id TEXT PRIMARY KEY,
    chain_id TEXT NOT NULL,
    symbol TEXT NOT NULL,
    aliases_json TEXT NOT NULL DEFAULT '[]',
    contract_address TEXT NOT NULL,
    decimals INTEGER NOT NULL DEFAULT 6,
    is_enabled BOOLEAN NOT NULL DEFAULT 1,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(chain_id, symbol),
    UNIQUE(chain_id, contract_address),
    FOREIGN KEY (chain_id) REFERENCES chain_configs(chain_id) ON DELETE CASCADE
);
CREATE INDEX idx_token_configs_chain ON token_configs(chain_id, is_enabled);

-- +goose Down
DROP TABLE IF EXISTS token_configs;
DROP TABLE IF EXISTS chain_configs;
