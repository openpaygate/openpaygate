package solana

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/scanner"
)

func init() {
	scanner.RegisterBuilder(string(chain.FamilySolana), func(cc *domain.ChainConfig, _ string) (domain.ChainScanner, error) {
		return NewScanner(cc.RPCURLs)
	})
}

const (
	solanaSigPageLimit     = 50
	solanaMaxPagesPerScan  = 10
	solanaATACacheTTL      = 60 * time.Second
	solanaMaxTxCacheSize   = 5000
	solanaMaxATACacheSize  = 2000
)

type cachedATA struct {
	accounts  []string
	fetchedAt time.Time
}

type cachedSolTx struct {
	slot   uint64
	events []domain.TransferEvent
}

// Scanner implements domain.ChainScanner for Solana SPL & Token-2022 transfers without solana-go dependency.
type Scanner struct {
	rpc          *scanner.RPCClient
	tokens       []chain.TokenMeta
	tokensByMint map[string]chain.TokenMeta // canonical Base58 mint -> TokenMeta
	mintsBySym   map[string][32]byte        // mint symbol -> 32-byte mint pubkey
	txCache      *scanner.LRUCache[string, cachedSolTx]
	ataCache     *scanner.LRUCache[string, cachedATA]
}

func NewScanner(rpcURLs []string) (*Scanner, error) {
	meta, ok := chain.GetChain("solana")
	if !ok {
		return nil, fmt.Errorf("solana chain metadata missing")
	}
	tokens := make([]chain.TokenMeta, 0, len(meta.Tokens))
	byMint := make(map[string]chain.TokenMeta, len(meta.Tokens))
	mintsBySym := make(map[string][32]byte, len(meta.Tokens))
	for _, tm := range meta.Tokens {
		if !tm.IsEnabled || tm.ContractAddress == "" {
			continue
		}
		pk, err := chain.ParseSolanaPubkey(tm.ContractAddress)
		if err != nil {
			return nil, fmt.Errorf("invalid solana mint %s for %s: %w", tm.ContractAddress, tm.Symbol, err)
		}
		normMint := chain.FormatSolanaPubkey(pk)
		tm.ContractAddress = normMint
		tokens = append(tokens, tm)
		byMint[normMint] = tm
		mintsBySym[tm.Symbol] = pk
	}
	return &Scanner{
		rpc:          scanner.NewRPCClient(rpcURLs, 15*time.Second, nil),
		tokens:       tokens,
		tokensByMint: byMint,
		mintsBySym:   mintsBySym,
		txCache:      scanner.NewLRUCache[string, cachedSolTx](solanaMaxTxCacheSize),
		ataCache:     scanner.NewLRUCache[string, cachedATA](solanaMaxATACacheSize),
	}, nil
}

func (s *Scanner) ChainID() string { return "solana" }

func (s *Scanner) GetLatestBlock(ctx context.Context) (uint64, error) {
	var slot uint64
	err := s.rpc.CallJSONRPC(ctx, "getSlot", []any{map[string]string{"commitment": "confirmed"}}, &slot)
	return slot, err
}

func (s *Scanner) ScanBlockRange(ctx context.Context, fromSlot, toSlot uint64, watchAddresses []string) ([]domain.TransferEvent, error) {
	if len(watchAddresses) == 0 || len(s.tokens) == 0 {
		return nil, nil
	}

	watchSet := make(map[string]struct{}, len(watchAddresses))
	querySet := make(map[string]struct{}, len(watchAddresses)*3)
	queryAddrs := make([]string, 0, len(watchAddresses)*3)
	addQueryAddr := func(addr string) {
		if _, exists := querySet[addr]; !exists {
			querySet[addr] = struct{}{}
			queryAddrs = append(queryAddrs, addr)
		}
	}

	for _, rawOwner := range watchAddresses {
		ownerPK, err := chain.ParseSolanaPubkey(rawOwner)
		if err != nil {
			continue
		}
		ownerStr := chain.FormatSolanaPubkey(ownerPK)
		watchSet[ownerStr] = struct{}{}
		addQueryAddr(ownerStr)

		for _, tm := range s.tokens {
			// Offline deterministic canonical ATA derivation (SPL + Token-2022) eliminates 60s new-ATA blind window.
			if mintPK, ok := s.mintsBySym[tm.Symbol]; ok {
				if ata, err := chain.DeriveSolanaATA(ownerPK, mintPK, chain.SolanaTokenProgramID); err == nil {
					addQueryAddr(chain.FormatSolanaPubkey(ata))
				}
			}
			// Also discover any non-canonical token accounts via cached RPC lookup.
			accs, err := s.getTokenAccounts(ctx, ownerStr, tm.ContractAddress)
			if err != nil {
				return nil, err
			}
			for _, a := range accs {
				addQueryAddr(a)
			}
		}
	}

	sigSet := make(map[string]struct{})
	var candidateSigs []string
	for _, addr := range queryAddrs {
		sigs, err := s.collectSignaturesInRange(ctx, addr, fromSlot, toSlot)
		if err != nil {
			return nil, err
		}
		for _, sig := range sigs {
			if _, seen := sigSet[sig]; !seen {
				sigSet[sig] = struct{}{}
				candidateSigs = append(candidateSigs, sig)
			}
		}
	}

	var out []domain.TransferEvent
	for _, sig := range candidateSigs {
		parsed, ok := s.txCache.Get(sig)
		if !ok {
			var found bool
			var err error
			parsed, found, err = s.fetchAndParseTx(ctx, sig)
			if err != nil {
				return nil, err
			}
			if !found {
				// Do NOT negative-cache unindexed null transactions!
				continue
			}
			s.txCache.Put(sig, parsed)
		}
		if parsed.slot < fromSlot || parsed.slot > toSlot {
			continue
		}
		for _, ev := range parsed.events {
			if _, watched := watchSet[ev.ToAddress]; watched {
				out = append(out, ev)
			}
		}
	}
	return out, nil
}

func (s *Scanner) GetTxStatus(ctx context.Context, txHash string) (uint64, string, bool, error) {
	var resp struct {
		Value []*struct {
			Slot               uint64 `json:"slot"`
			Err                any    `json:"err"`
			ConfirmationStatus string `json:"confirmationStatus"`
		} `json:"value"`
	}
	err := s.rpc.CallJSONRPC(ctx, "getSignatureStatuses", []any{
		[]string{txHash},
		map[string]bool{"searchTransactionHistory": true},
	}, &resp)
	if err != nil {
		return 0, "", false, err
	}
	if len(resp.Value) == 0 || resp.Value[0] == nil {
		return 0, "", false, domain.ErrNotFound
	}
	st := resp.Value[0]
	return st.Slot, "", st.Err != nil, nil
}

func (s *Scanner) getTokenAccounts(ctx context.Context, owner, mint string) ([]string, error) {
	key := owner + ":" + mint
	now := time.Now()
	if cached, ok := s.ataCache.Get(key); ok && now.Sub(cached.fetchedAt) < solanaATACacheTTL {
		return cached.accounts, nil
	}

	var resp struct {
		Value []struct {
			Pubkey string `json:"pubkey"`
		} `json:"value"`
	}
	err := s.rpc.CallJSONRPC(ctx, "getTokenAccountsByOwner", []any{
		owner,
		map[string]string{"mint": mint},
		map[string]string{"encoding": "jsonParsed", "commitment": "confirmed"},
	}, &resp)
	if err != nil {
		return nil, err
	}
	accs := make([]string, 0, len(resp.Value))
	for _, v := range resp.Value {
		if pk, err := chain.ParseSolanaPubkey(v.Pubkey); err == nil {
			accs = append(accs, chain.FormatSolanaPubkey(pk))
		}
	}

	s.ataCache.Put(key, cachedATA{accounts: accs, fetchedAt: now})
	return accs, nil
}

func (s *Scanner) collectSignaturesInRange(ctx context.Context, addr string, fromSlot, toSlot uint64) ([]string, error) {
	var (
		out    []string
		before string
	)
	for page := 0; page < solanaMaxPagesPerScan; page++ {
		opts := map[string]any{"limit": solanaSigPageLimit, "commitment": "confirmed"}
		if before != "" {
			opts["before"] = before
		}
		var items []struct {
			Signature string `json:"signature"`
			Slot      uint64 `json:"slot"`
			Err       any    `json:"err"`
		}
		if err := s.rpc.CallJSONRPC(ctx, "getSignaturesForAddress", []any{addr, opts}, &items); err != nil {
			return nil, err
		}
		if len(items) == 0 {
			break
		}
		reachedBeforeFrom := false
		for _, it := range items {
			if it.Slot < fromSlot {
				reachedBeforeFrom = true
				break
			}
			if it.Slot > toSlot || it.Err != nil {
				continue
			}
			out = append(out, it.Signature)
		}
		if reachedBeforeFrom || len(items) < solanaSigPageLimit {
			break
		}
		if page == solanaMaxPagesPerScan-1 {
			slog.Warn("solana signature pagination hit page cap before fromSlot", "addr", addr, "from_slot", fromSlot, "to_slot", toSlot)
		}
		before = items[len(items)-1].Signature
	}
	return out, nil
}

type solTokenBalance struct {
	AccountIndex  uint32 `json:"accountIndex"`
	Mint          string `json:"mint"`
	Owner         string `json:"owner"`
	UITokenAmount struct {
		Amount   string `json:"amount"`
		Decimals uint8  `json:"decimals"`
	} `json:"uiTokenAmount"`
}

func (s *Scanner) fetchAndParseTx(ctx context.Context, sig string) (cachedSolTx, bool, error) {
	var raw json.RawMessage
	err := s.rpc.CallJSONRPC(ctx, "getTransaction", []any{
		sig,
		map[string]any{"encoding": "jsonParsed", "commitment": "confirmed", "maxSupportedTransactionVersion": 0},
	}, &raw)
	if err != nil {
		return cachedSolTx{}, false, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return cachedSolTx{}, false, nil
	}

	var tx struct {
		Slot        uint64 `json:"slot"`
		BlockTime   *int64 `json:"blockTime"`
		Transaction struct {
			Message struct {
				AccountKeys []json.RawMessage `json:"accountKeys"`
			} `json:"message"`
		} `json:"transaction"`
		Meta *struct {
			Err               any               `json:"err"`
			PreTokenBalances  []solTokenBalance `json:"preTokenBalances"`
			PostTokenBalances []solTokenBalance `json:"postTokenBalances"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &tx); err != nil {
		return cachedSolTx{}, false, fmt.Errorf("decode solana tx %s: %w", sig, err)
	}
	if tx.Meta == nil || tx.Meta.Err != nil {
		return cachedSolTx{slot: tx.Slot}, true, nil
	}

	blockTime := time.Now().UTC().Unix()
	if tx.BlockTime != nil {
		blockTime = *tx.BlockTime
	}
	feePayer := extractFirstPubkey(tx.Transaction.Message.AccountKeys)

	type balKey struct {
		accountIndex uint32
		mint         string
	}
	preMap := make(map[balKey]solTokenBalance, len(tx.Meta.PreTokenBalances))
	for _, b := range tx.Meta.PreTokenBalances {
		preMap[balKey{b.AccountIndex, b.Mint}] = b
	}

	// Aggregate net delta per (owner, mint) so internal self-transfers between two ATAs of the same owner
	// produce 0 net inflow and cannot spoof external payment.
	type ownerMint struct{ owner, mint string }
	netByOwner := make(map[ownerMint]*big.Int)
	firstIdxByOwner := make(map[ownerMint]uint32)
	debitOwnerByMint := make(map[string]string)

	addDelta := func(owner, mint string, idx uint32, delta *big.Int) {
		if owner == "" || delta == nil || delta.Sign() == 0 {
			return
		}
		pk, err := chain.ParseSolanaPubkey(owner)
		if err != nil {
			return
		}
		normOwner := chain.FormatSolanaPubkey(pk)
		k := ownerMint{normOwner, mint}
		if cur, ok := netByOwner[k]; ok {
			cur.Add(cur, delta)
		} else {
			netByOwner[k] = new(big.Int).Set(delta)
			firstIdxByOwner[k] = idx
		}
	}

	postSeen := make(map[balKey]struct{}, len(tx.Meta.PostTokenBalances))
	for _, post := range tx.Meta.PostTokenBalances {
		if mintPK, err := chain.ParseSolanaPubkey(post.Mint); err == nil {
			if tm, ok := s.tokensByMint[chain.FormatSolanaPubkey(mintPK)]; ok && post.UITokenAmount.Decimals != tm.Decimals {
				slog.Warn("solana token decimals mismatch", "mint", post.Mint, "chain_decimals", post.UITokenAmount.Decimals, "config_decimals", tm.Decimals)
				continue
			}
		}
		k := balKey{post.AccountIndex, post.Mint}
		postSeen[k] = struct{}{}
		pre := preMap[k]
		delta := subRawAmounts(post.UITokenAmount.Amount, pre.UITokenAmount.Amount)
		owner := strings.TrimSpace(post.Owner)
		if owner == "" {
			owner = strings.TrimSpace(pre.Owner)
		}
		addDelta(owner, post.Mint, post.AccountIndex, delta)
	}
	for k, pre := range preMap {
		if _, ok := postSeen[k]; ok {
			continue
		}
		if preAmt, ok := parseBigInt(pre.UITokenAmount.Amount); ok && preAmt.Sign() > 0 {
			addDelta(strings.TrimSpace(pre.Owner), pre.Mint, pre.AccountIndex, new(big.Int).Neg(preAmt))
		}
	}

	for om, net := range netByOwner {
		if net.Sign() < 0 && debitOwnerByMint[om.mint] == "" {
			debitOwnerByMint[om.mint] = om.owner
		}
	}

	var events []domain.TransferEvent
	for om, net := range netByOwner {
		if net.Sign() <= 0 {
			continue
		}
		mintPK, err := chain.ParseSolanaPubkey(om.mint)
		if err != nil {
			continue
		}
		tm, ok := s.tokensByMint[chain.FormatSolanaPubkey(mintPK)]
		if !ok {
			continue
		}
		fromOwner := debitOwnerByMint[om.mint]
		if fromOwner == "" || fromOwner == om.owner {
			fromOwner = feePayer
		}
		if fromPK, err := chain.ParseSolanaPubkey(fromOwner); err == nil {
			fromOwner = chain.FormatSolanaPubkey(fromPK)
		}
		events = append(events, domain.TransferEvent{
			Chain:       "solana",
			Asset:       tm.Symbol,
			TxHash:      sig,
			LogIndex:    firstIdxByOwner[om],
			BlockNumber: tx.Slot,
			BlockHash:   "",
			FromAddress: fromOwner,
			ToAddress:   om.owner,
			AmountRaw:   net.String(),
			Decimals:    tm.Decimals,
			Timestamp:   blockTime,
		})
	}
	return cachedSolTx{slot: tx.Slot, events: events}, true, nil
}

func parseBigInt(s string) (*big.Int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return big.NewInt(0), true
	}
	v, ok := new(big.Int).SetString(s, 10)
	return v, ok
}

func subRawAmounts(postStr, preStr string) *big.Int {
	post, ok1 := parseBigInt(postStr)
	pre, ok2 := parseBigInt(preStr)
	if !ok1 || !ok2 {
		return nil
	}
	return new(big.Int).Sub(post, pre)
}

func extractFirstPubkey(keys []json.RawMessage) string {
	if len(keys) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(keys[0], &s); err == nil && s != "" {
		return s
	}
	var obj struct {
		Pubkey string `json:"pubkey"`
	}
	if err := json.Unmarshal(keys[0], &obj); err == nil {
		return obj.Pubkey
	}
	return ""
}
