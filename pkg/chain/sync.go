package chain

import (
	"context"
	"strings"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

// ChainConfigReader is the subset of domain.Store needed to synchronize runtime chain/token registry.
type ChainConfigReader interface {
	ListChainConfigs(ctx context.Context) ([]*domain.ChainConfig, error)
	ListTokenConfigs(ctx context.Context, chainID string) ([]*domain.TokenConfig, error)
}

// SyncChainRegistry loads all chain_configs and token_configs from store and atomically replaces the active registry.
func SyncChainRegistry(ctx context.Context, st ChainConfigReader) error {
	chains, err := st.ListChainConfigs(ctx)
	if err != nil || len(chains) == 0 {
		return err
	}
	tokens, err := st.ListTokenConfigs(ctx, "")
	if err != nil {
		return err
	}
	tokByChain := make(map[string]map[string]TokenMeta, len(chains))
	for _, t := range tokens {
		if tokByChain[t.ChainID] == nil {
			tokByChain[t.ChainID] = make(map[string]TokenMeta)
		}
		sym := strings.ToUpper(strings.TrimSpace(t.Symbol))
		tokByChain[t.ChainID][sym] = TokenMeta{
			Symbol:          sym,
			Aliases:         t.Aliases,
			ContractAddress: t.ContractAddress,
			Decimals:        t.Decimals,
			IsEnabled:       t.IsEnabled,
		}
	}
	metas := make([]ChainMeta, 0, len(chains))
	for _, c := range chains {
		tmap := tokByChain[c.ChainID]
		if tmap == nil {
			tmap = make(map[string]TokenMeta)
		}
		metas = append(metas, ChainMeta{
			ID:                   c.ChainID,
			Name:                 c.Name,
			Family:               Family(c.Family),
			TokenStandard:        c.TokenStandard,
			EVMChainID:           c.EVMChainID,
			ExplorerTxBaseURL:    c.ExplorerTxBaseURL,
			ExplorerTokenBaseURL: c.ExplorerTokenBaseURL,
			RequiredConfirmations: c.RequiredConfirmations,
			ReorgLookbackBlocks:  c.ReorgLookbackBlocks,
			MaxScanBlockRange:    c.MaxScanBlockRange,
			IsEnabled:            c.IsEnabled,
			Tokens:               tmap,
		})
	}
	ReplaceRegistry(metas)
	return nil
}
