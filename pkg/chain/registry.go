package chain

import (
	"fmt"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/shopspring/decimal"
)

type Family string

const (
	FamilyEVM    Family = "evm"
	FamilyTron   Family = "tron"
	FamilySolana Family = "solana"
)

type TokenMeta struct {
	Symbol          string
	Aliases         []string
	ContractAddress string
	Decimals        uint8
	IsEnabled       bool
}

type ChainMeta struct {
	ID                    string
	Name                  string
	Family                Family
	TokenStandard         string // e.g. TRC-20, BEP-20, ERC-20
	EVMChainID            uint64 // non-zero for EVM chains
	ExplorerTxBaseURL     string // prefix before txHash
	ExplorerTokenBaseURL  string // prefix before token contract address
	RequiredConfirmations int
	ReorgLookbackBlocks   uint64
	MaxScanBlockRange     uint64
	IsEnabled             bool
	Tokens                map[string]TokenMeta
}

type chainEntry struct {
	meta       ChainMeta
	aliasToSym map[string]string // deterministic uppercase alias -> canonical symbol
}

type registrySnapshot struct {
	byID  map[string]chainEntry
	order []string
	list  []ChainMeta // pre-built read-only slice in display order
}

var defaultChains = []ChainMeta{
	{
		ID: "tron", Name: "Tron", Family: FamilyTron, TokenStandard: "TRC-20",
		ExplorerTxBaseURL: "https://tronscan.org/#/transaction/", ExplorerTokenBaseURL: "https://tronscan.org/#/token20/",
		RequiredConfirmations: 19, ReorgLookbackBlocks: 20, MaxScanBlockRange: 50, IsEnabled: true,
		Tokens: map[string]TokenMeta{
			"USDT": {Symbol: "USDT", ContractAddress: "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t", Decimals: 6, IsEnabled: true},
		},
	},
	{
		ID: "solana", Name: "Solana", Family: FamilySolana, TokenStandard: "SPL",
		ExplorerTxBaseURL: "https://solscan.io/tx/", ExplorerTokenBaseURL: "https://solscan.io/token/",
		RequiredConfirmations: 32, ReorgLookbackBlocks: 64, MaxScanBlockRange: 1000, IsEnabled: true,
		Tokens: map[string]TokenMeta{
			"USDC": {Symbol: "USDC", ContractAddress: "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v", Decimals: 6, IsEnabled: true},
			"USDT": {Symbol: "USDT", ContractAddress: "Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB", Decimals: 6, IsEnabled: true},
		},
	},
	{
		ID: "bsc", Name: "BNB Smart Chain", Family: FamilyEVM, TokenStandard: "BEP-20", EVMChainID: 56,
		ExplorerTxBaseURL: "https://bscscan.com/tx/", ExplorerTokenBaseURL: "https://bscscan.com/token/",
		RequiredConfirmations: 15, ReorgLookbackBlocks: 20, MaxScanBlockRange: 80, IsEnabled: true,
		Tokens: map[string]TokenMeta{
			"USDT": {Symbol: "USDT", ContractAddress: "0x55d398326f99059ff775485246999027b3197955", Decimals: 18, IsEnabled: true},
			"USDC": {Symbol: "USDC", ContractAddress: "0x8ac76a51cc950d9822d68b83fe1ad97b32cd580d", Decimals: 18, IsEnabled: true},
		},
	},
	{
		ID: "base", Name: "Base", Family: FamilyEVM, TokenStandard: "ERC-20", EVMChainID: 8453,
		ExplorerTxBaseURL: "https://basescan.org/tx/", ExplorerTokenBaseURL: "https://basescan.org/token/",
		RequiredConfirmations: 20, ReorgLookbackBlocks: 30, MaxScanBlockRange: 80, IsEnabled: true,
		Tokens: map[string]TokenMeta{
			"USDC": {Symbol: "USDC", ContractAddress: "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913", Decimals: 6, IsEnabled: true},
		},
	},
	{
		ID: "polygon", Name: "Polygon PoS", Family: FamilyEVM, TokenStandard: "ERC-20", EVMChainID: 137,
		ExplorerTxBaseURL: "https://polygonscan.com/tx/", ExplorerTokenBaseURL: "https://polygonscan.com/token/",
		RequiredConfirmations: 20, ReorgLookbackBlocks: 64, MaxScanBlockRange: 80, IsEnabled: true,
		Tokens: map[string]TokenMeta{
			"USDT0": {Symbol: "USDT0", Aliases: []string{"USDT"}, ContractAddress: "0xc2132D05D31c914a87C6611C10748AEb04B58e8F", Decimals: 6, IsEnabled: true},
			"USDC":  {Symbol: "USDC", ContractAddress: "0x3c499c542cEF5E3811e1192ce70d8cC03d5c3359", Decimals: 6, IsEnabled: true},
		},
	},
	{
		ID: "arbitrum", Name: "Arbitrum One", Family: FamilyEVM, TokenStandard: "ERC-20", EVMChainID: 42161,
		ExplorerTxBaseURL: "https://arbiscan.io/tx/", ExplorerTokenBaseURL: "https://arbiscan.io/token/",
		RequiredConfirmations: 12, ReorgLookbackBlocks: 20, MaxScanBlockRange: 80, IsEnabled: true,
		Tokens: map[string]TokenMeta{
			"USDT0": {Symbol: "USDT0", Aliases: []string{"USDT"}, ContractAddress: "0xFd086bC7CD5C481DCC9C85ebE478A1C0b69FCbb9", Decimals: 6, IsEnabled: true},
			"USDC":  {Symbol: "USDC", ContractAddress: "0xaf88d065e77c8cC2239327C5EDb3A432268e5831", Decimals: 6, IsEnabled: true},
		},
	},
	{
		ID: "ethereum", Name: "Ethereum", Family: FamilyEVM, TokenStandard: "ERC-20", EVMChainID: 1,
		ExplorerTxBaseURL: "https://etherscan.io/tx/", ExplorerTokenBaseURL: "https://etherscan.io/token/",
		RequiredConfirmations: 12, ReorgLookbackBlocks: 12, MaxScanBlockRange: 80, IsEnabled: true,
		Tokens: map[string]TokenMeta{
			"USDT": {Symbol: "USDT", ContractAddress: "0xdAC17F958D2ee523a2206206994597C13D831ec7", Decimals: 6, IsEnabled: true},
			"USDC": {Symbol: "USDC", ContractAddress: "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48", Decimals: 6, IsEnabled: true},
		},
	},
}

var activeSnap atomic.Pointer[registrySnapshot]

func init() {
	ResetDefaultRegistry()
}

func buildSnapshot(chains []ChainMeta) *registrySnapshot {
	snap := &registrySnapshot{
		byID:  make(map[string]chainEntry, len(chains)),
		order: make([]string, 0, len(chains)),
		list:  make([]ChainMeta, 0, len(chains)),
	}
	for _, cm := range chains {
		id := strings.ToLower(strings.TrimSpace(cm.ID))
		if id == "" {
			continue
		}
		cp := cm
		cp.ID = id
		cp.Tokens = make(map[string]TokenMeta, len(cm.Tokens))
		aliasMap := make(map[string]string)

		// Sort token symbols so alias resolution is 100% deterministic.
		syms := make([]string, 0, len(cm.Tokens))
		for k := range cm.Tokens {
			syms = append(syms, k)
		}
		sort.Strings(syms)

		for _, k := range syms {
			tv := cm.Tokens[k]
			sym := strings.ToUpper(strings.TrimSpace(tv.Symbol))
			if sym == "" {
				sym = strings.ToUpper(strings.TrimSpace(k))
			}
			tv.Symbol = sym
			if norm, err := NormalizeAddressByFamily(cp.Family, tv.ContractAddress); err == nil {
				tv.ContractAddress = norm
			}
			if len(tv.Aliases) > 0 {
				tv.Aliases = append([]string(nil), tv.Aliases...)
				for _, al := range tv.Aliases {
					alNorm := strings.ToUpper(strings.TrimSpace(al))
					if alNorm != "" {
						if _, exists := aliasMap[alNorm]; !exists {
							aliasMap[alNorm] = sym
						}
					}
				}
			}
			cp.Tokens[sym] = tv
		}
		if _, hasUSDT := cp.Tokens["USDT"]; !hasUSDT {
			if _, hasUSDT0 := cp.Tokens["USDT0"]; hasUSDT0 {
				if _, exists := aliasMap["USDT"]; !exists {
					aliasMap["USDT"] = "USDT0"
				}
			}
		}

		if _, dup := snap.byID[id]; !dup {
			snap.order = append(snap.order, id)
		}
		snap.byID[id] = chainEntry{meta: cp, aliasToSym: aliasMap}
	}
	for _, id := range snap.order {
		snap.list = append(snap.list, snap.byID[id].meta)
	}
	return snap
}

// ResetDefaultRegistry restores the in-memory registry to the built-in defaults.
func ResetDefaultRegistry() {
	activeSnap.Store(buildSnapshot(defaultChains))
}

// DefaultChains returns the built-in default chains in display order (used for initial DB seeding).
func DefaultChains() []ChainMeta {
	snap := buildSnapshot(defaultChains)
	out := make([]ChainMeta, len(snap.list))
	copy(out, snap.list)
	return out
}

// ReplaceRegistry atomically updates the active runtime chain/token registry from database configs.
func ReplaceRegistry(chains []ChainMeta) {
	activeSnap.Store(buildSnapshot(chains))
}

// ListChains returns all registered chains in display order (zero-lock, zero-hash read path).
func ListChains() []ChainMeta {
	snap := activeSnap.Load()
	out := make([]ChainMeta, len(snap.list))
	copy(out, snap.list)
	return out
}

// ExplorerTokenURL returns the block explorer URL for a token contract, or "" if unavailable.
func (c ChainMeta) ExplorerTokenURL(contractAddr string) string {
	if c.ExplorerTokenBaseURL == "" || strings.TrimSpace(contractAddr) == "" {
		return ""
	}
	return c.ExplorerTokenBaseURL + strings.TrimSpace(contractAddr)
}

// GetChain returns the immutable ChainMeta for chainID with zero locking and zero deep cloning.
func GetChain(chainID string) (ChainMeta, bool) {
	snap := activeSnap.Load()
	entry, ok := snap.byID[strings.ToLower(strings.TrimSpace(chainID))]
	if !ok {
		return ChainMeta{}, false
	}
	return entry.meta, true
}

func GetToken(chainID, asset string) (ChainMeta, TokenMeta, error) {
	snap := activeSnap.Load()
	entry, ok := snap.byID[strings.ToLower(strings.TrimSpace(chainID))]
	if !ok {
		return ChainMeta{}, TokenMeta{}, fmt.Errorf("unsupported chain: %s", chainID)
	}
	normAsset := strings.ToUpper(strings.TrimSpace(asset))
	tm, ok := entry.meta.Tokens[normAsset]
	if !ok {
		if targetSym, found := entry.aliasToSym[normAsset]; found {
			tm, ok = entry.meta.Tokens[targetSym]
		}
	}
	if !ok {
		return ChainMeta{}, TokenMeta{}, fmt.Errorf("unsupported asset %s on chain %s", asset, chainID)
	}
	return entry.meta, tm, nil
}

// NormalizeAddress standardizes and validates addresses using zero-bloat built-in primitives.
func NormalizeAddress(chainID, addr string) (string, error) {
	snap := activeSnap.Load()
	entry, ok := snap.byID[strings.ToLower(strings.TrimSpace(chainID))]
	if !ok {
		return "", fmt.Errorf("unsupported chain: %s", chainID)
	}
	return NormalizeAddressByFamily(entry.meta.Family, addr)
}

// NormalizeAddressByFamily validates and returns the canonical address string for the given chain family.
func NormalizeAddressByFamily(family Family, addr string) (string, error) {
	trimmed := strings.TrimSpace(addr)
	switch family {
	case FamilyEVM:
		return ChecksumEVMAddress(trimmed)
	case FamilyTron:
		payload, version, err := Base58CheckDecode(trimmed)
		if err != nil || version != 0x41 || len(payload) != 20 {
			return "", fmt.Errorf("invalid Tron Base58Check address: %s", addr)
		}
		return Base58CheckEncode(payload, version), nil
	case FamilySolana:
		pk, err := ParseSolanaPubkey(trimmed)
		if err != nil {
			return "", err
		}
		return FormatSolanaPubkey(pk), nil
	default:
		return "", fmt.Errorf("unsupported chain family: %s", family)
	}
}

// ParseRawAmount converts an on-chain integer string into a fixed-point Decimal using token decimals.
func ParseRawAmount(raw string, decimals uint8) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil {
		return decimal.Zero, fmt.Errorf("invalid raw amount %q: %w", raw, err)
	}
	return d.Shift(-int32(decimals)), nil
}
