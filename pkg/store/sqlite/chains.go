package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

const selectChainConfigSQL = `
SELECT chain_id, name, family, token_standard, evm_chain_id,
       explorer_tx_base_url, explorer_token_base_url, rpc_urls_json, api_key_enc,
       required_confirmations, reorg_lookback_blocks, max_scan_block_range,
       is_enabled, sort_order, updated_at
FROM chain_configs`

const selectTokenConfigSQL = `
SELECT id, chain_id, symbol, aliases_json, contract_address, decimals, is_enabled, sort_order, created_at, updated_at
FROM token_configs`

func scanChainConfig(rs rowScanner) (*domain.ChainConfig, error) {
	var (
		c                            domain.ChainConfig
		rpcJSON                      string
		apiKeyEnc                    sql.NullString
		evmChainID, reorgBlk, maxRng int64
	)
	err := rs.Scan(
		&c.ChainID, &c.Name, &c.Family, &c.TokenStandard, &evmChainID,
		&c.ExplorerTxBaseURL, &c.ExplorerTokenBaseURL, &rpcJSON, &apiKeyEnc,
		&c.RequiredConfirmations, &reorgBlk, &maxRng,
		&c.IsEnabled, &c.SortOrder, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.EVMChainID, c.ReorgLookbackBlocks, c.MaxScanBlockRange = uint64(evmChainID), uint64(reorgBlk), uint64(maxRng)
	c.APIKeyEnc = apiKeyEnc.String
	if rpcJSON != "" {
		if err := json.Unmarshal([]byte(rpcJSON), &c.RPCURLs); err != nil {
			return nil, fmt.Errorf("decode rpc_urls_json for %s: %w", c.ChainID, err)
		}
	}
	return &c, nil
}

func scanTokenConfig(rs rowScanner) (*domain.TokenConfig, error) {
	var (
		t           domain.TokenConfig
		aliasesJSON string
		decimals    int
	)
	err := rs.Scan(
		&t.ID, &t.ChainID, &t.Symbol, &aliasesJSON, &t.ContractAddress,
		&decimals, &t.IsEnabled, &t.SortOrder, &t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Decimals = uint8(decimals)
	if aliasesJSON != "" {
		if err := json.Unmarshal([]byte(aliasesJSON), &t.Aliases); err != nil {
			return nil, fmt.Errorf("decode aliases_json for %s: %w", t.ID, err)
		}
	}
	return &t, nil
}

func (q *repo) ListChainConfigs(ctx context.Context) ([]*domain.ChainConfig, error) {
	rows, err := q.r.QueryContext(ctx, selectChainConfigSQL+` ORDER BY sort_order ASC, chain_id ASC`)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanChainConfig)
}

func (q *repo) GetChainConfig(ctx context.Context, chainID string) (*domain.ChainConfig, error) {
	return scanChainConfig(q.r.QueryRowContext(ctx, selectChainConfigSQL+` WHERE chain_id = ?`, chainID))
}

func (q *repo) UpsertChainConfig(ctx context.Context, cfg *domain.ChainConfig) error {
	urls := cfg.RPCURLs
	if urls == nil {
		urls = []string{}
	}
	rpcJSON, err := json.Marshal(urls)
	if err != nil {
		return err
	}
	now := cfg.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err = q.w.ExecContext(ctx, `
		INSERT INTO chain_configs (
			chain_id, name, family, token_standard, evm_chain_id,
			explorer_tx_base_url, explorer_token_base_url, rpc_urls_json, api_key_enc,
			required_confirmations, reorg_lookback_blocks, max_scan_block_range,
			is_enabled, sort_order, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(chain_id) DO UPDATE SET
			name = excluded.name, family = excluded.family, token_standard = excluded.token_standard,
			evm_chain_id = excluded.evm_chain_id, explorer_tx_base_url = excluded.explorer_tx_base_url,
			explorer_token_base_url = excluded.explorer_token_base_url, rpc_urls_json = excluded.rpc_urls_json,
			api_key_enc = excluded.api_key_enc, required_confirmations = excluded.required_confirmations,
			reorg_lookback_blocks = excluded.reorg_lookback_blocks, max_scan_block_range = excluded.max_scan_block_range,
			is_enabled = excluded.is_enabled, sort_order = excluded.sort_order, updated_at = excluded.updated_at`,
		cfg.ChainID, cfg.Name, cfg.Family, cfg.TokenStandard, int64(cfg.EVMChainID),
		cfg.ExplorerTxBaseURL, cfg.ExplorerTokenBaseURL, string(rpcJSON), nullString(cfg.APIKeyEnc),
		cfg.RequiredConfirmations, int64(cfg.ReorgLookbackBlocks), int64(cfg.MaxScanBlockRange),
		cfg.IsEnabled, cfg.SortOrder, now.UTC(),
	)
	return err
}

func (q *repo) ListTokenConfigs(ctx context.Context, chainID string) ([]*domain.TokenConfig, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if chainID != "" {
		rows, err = q.r.QueryContext(ctx, selectTokenConfigSQL+` WHERE chain_id = ? ORDER BY sort_order ASC, symbol ASC`, chainID)
	} else {
		rows, err = q.r.QueryContext(ctx, selectTokenConfigSQL+` ORDER BY chain_id ASC, sort_order ASC, symbol ASC`)
	}
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanTokenConfig)
}

func (q *repo) GetTokenConfigByID(ctx context.Context, id string) (*domain.TokenConfig, error) {
	return scanTokenConfig(q.r.QueryRowContext(ctx, selectTokenConfigSQL+` WHERE id = ?`, id))
}

func (q *repo) CreateTokenConfig(ctx context.Context, tok *domain.TokenConfig) error {
	aliases := tok.Aliases
	if aliases == nil {
		aliases = []string{}
	}
	aliasesJSON, err := json.Marshal(aliases)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = now
	}
	if tok.UpdatedAt.IsZero() {
		tok.UpdatedAt = now
	}
	_, err = q.w.ExecContext(ctx, `
		INSERT INTO token_configs (
			id, chain_id, symbol, aliases_json, contract_address, decimals, is_enabled, sort_order, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tok.ID, tok.ChainID, tok.Symbol, string(aliasesJSON), canonicalAddr(tok.ContractAddress),
		int(tok.Decimals), tok.IsEnabled, tok.SortOrder, tok.CreatedAt.UTC(), tok.UpdatedAt.UTC(),
	)
	if err != nil && isUniqueConstraint(err) {
		return fmt.Errorf("%w: token symbol or contract already exists on %s", domain.ErrConflict, tok.ChainID)
	}
	return err
}

func (q *repo) UpdateTokenConfig(ctx context.Context, tok *domain.TokenConfig) error {
	aliases := tok.Aliases
	if aliases == nil {
		aliases = []string{}
	}
	aliasesJSON, err := json.Marshal(aliases)
	if err != nil {
		return err
	}
	res, err := q.w.ExecContext(ctx, `
		UPDATE token_configs
		SET symbol = ?, aliases_json = ?, contract_address = ?, decimals = ?,
		    is_enabled = ?, sort_order = ?, updated_at = ?
		WHERE id = ?`,
		tok.Symbol, string(aliasesJSON), canonicalAddr(tok.ContractAddress), int(tok.Decimals),
		tok.IsEnabled, tok.SortOrder, time.Now().UTC(), tok.ID,
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("%w: token symbol or contract already exists on %s", domain.ErrConflict, tok.ChainID)
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (q *repo) DeleteTokenConfig(ctx context.Context, id string) error {
	res, err := q.w.ExecContext(ctx, `DELETE FROM token_configs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
