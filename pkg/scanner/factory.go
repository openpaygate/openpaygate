package scanner

import (
	"fmt"
	"sync"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/security"
)

// BuilderFunc constructs a ChainScanner for a ChainConfig and decrypted API key.
type BuilderFunc func(cc *domain.ChainConfig, apiKey string) (domain.ChainScanner, error)

var (
	buildersMu sync.RWMutex
	builders   = make(map[string]BuilderFunc)
)

// RegisterBuilder registers a ChainScanner constructor for a chain family (e.g. "evm", "tron", "solana").
func RegisterBuilder(family string, fn BuilderFunc) {
	buildersMu.Lock()
	defer buildersMu.Unlock()
	builders[family] = fn
}

// BuildChainScanner instantiates a ChainScanner from a persisted ChainConfig,
// decrypting any stored API key with masterKey. Returns (nil, nil) if disabled or no RPC URLs.
func BuildChainScanner(cc *domain.ChainConfig, masterKey []byte) (domain.ChainScanner, error) {
	if cc == nil || !cc.IsEnabled || len(cc.RPCURLs) == 0 {
		return nil, nil
	}
	apiKey := ""
	if cc.APIKeyEnc != "" {
		plain, err := security.DecryptAESGCM(masterKey, cc.APIKeyEnc)
		if err != nil {
			return nil, fmt.Errorf("decrypt %s api key: %w", cc.ChainID, err)
		}
		apiKey = string(plain)
	}
	return BuildChainScannerWithAPIKey(cc, apiKey)
}

// BuildChainScannerWithAPIKey instantiates a ChainScanner using an explicit plaintext API key.
func BuildChainScannerWithAPIKey(cc *domain.ChainConfig, apiKey string) (domain.ChainScanner, error) {
	if cc == nil || len(cc.RPCURLs) == 0 {
		return nil, nil
	}
	buildersMu.RLock()
	fn := builders[cc.Family]
	if fn == nil {
		fn = builders[string(chain.FamilyEVM)]
	}
	buildersMu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("no scanner builder registered for chain family %q", cc.Family)
	}
	return fn(cc, apiKey)
}
