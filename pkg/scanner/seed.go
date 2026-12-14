package scanner

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/security"
)

// SeedOptions configures initial chain_configs and token_configs seeding from environment defaults.
type SeedOptions struct {
	MasterKey  []byte
	EnvRPCs    map[string][]string
	TronAPIKey string
}

// SeedChainConfigs populates default chain and token configurations if missing,
// and backfills empty disabled chain RPC URLs from environment overrides without overwriting admin edits.
func SeedChainConfigs(ctx context.Context, st domain.Store, opts SeedOptions) error {
	existing, err := st.ListChainConfigs(ctx)
	if err != nil {
		return err
	}
	existingByID := make(map[string]*domain.ChainConfig, len(existing))
	for _, c := range existing {
		existingByID[c.ChainID] = c
	}

	now := time.Now().UTC()
	for idx, cm := range chain.DefaultChains() {
		urls := opts.EnvRPCs[cm.ID]
		if cur, exists := existingByID[cm.ID]; exists {
			if !cur.IsEnabled && len(cur.RPCURLs) == 0 && len(urls) > 0 {
				cur.RPCURLs = urls
				cur.IsEnabled = true
				cur.UpdatedAt = now
				if cm.ID == "tron" && opts.TronAPIKey != "" && cur.APIKeyEnc == "" {
					enc, err := security.EncryptAESGCM(opts.MasterKey, []byte(opts.TronAPIKey))
					if err != nil {
						return err
					}
					cur.APIKeyEnc = enc
				}
				if err := st.UpsertChainConfig(ctx, cur); err != nil {
					return err
				}
				slog.Info("backfilled empty chain RPC configuration from environment", "chain", cm.ID, "rpc_count", len(urls))
			} else if len(cur.RPCURLs) > 0 && len(urls) > 0 {
				slog.Info("chain RPC already configured in database; keeping admin database configuration", "chain", cm.ID)
			}
			continue
		}

		apiKeyEnc := ""
		if cm.ID == "tron" && opts.TronAPIKey != "" {
			enc, err := security.EncryptAESGCM(opts.MasterKey, []byte(opts.TronAPIKey))
			if err != nil {
				return err
			}
			apiKeyEnc = enc
		}
		cc := &domain.ChainConfig{
			ChainID:               cm.ID,
			Name:                  cm.Name,
			Family:                string(cm.Family),
			TokenStandard:         cm.TokenStandard,
			EVMChainID:            cm.EVMChainID,
			ExplorerTxBaseURL:     cm.ExplorerTxBaseURL,
			ExplorerTokenBaseURL:  cm.ExplorerTokenBaseURL,
			RPCURLs:               urls,
			APIKeyEnc:             apiKeyEnc,
			RequiredConfirmations: cm.RequiredConfirmations,
			ReorgLookbackBlocks:   cm.ReorgLookbackBlocks,
			MaxScanBlockRange:     cm.MaxScanBlockRange,
			IsEnabled:             len(urls) > 0,
			SortOrder:             idx * 10,
			UpdatedAt:             now,
		}
		if err := st.UpsertChainConfig(ctx, cc); err != nil {
			return err
		}

		tIdx := 0
		for _, tm := range cm.Tokens {
			tid, err := security.RandomHex(8)
			if err != nil {
				return fmt.Errorf("generate token id: %w", err)
			}
			tc := &domain.TokenConfig{
				ID:              "tok_" + tid,
				ChainID:         cm.ID,
				Symbol:          tm.Symbol,
				Aliases:         tm.Aliases,
				ContractAddress: tm.ContractAddress,
				Decimals:        tm.Decimals,
				IsEnabled:       true,
				SortOrder:       tIdx * 10,
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			if err := st.CreateTokenConfig(ctx, tc); err != nil {
				return err
			}
			tIdx++
		}
	}
	return nil
}
