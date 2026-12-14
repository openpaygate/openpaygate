package admin

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/openpaygate/openpaygate/pkg/api/httputil"
	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/scanner"
	_ "github.com/openpaygate/openpaygate/pkg/scanner/evm"
	_ "github.com/openpaygate/openpaygate/pkg/scanner/solana"
	_ "github.com/openpaygate/openpaygate/pkg/scanner/tron"
	"github.com/openpaygate/openpaygate/pkg/security"
)

var (
	validChainIDRe     = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)
	safeProbeClient    = security.NewSafeWebhookClient(6 * time.Second)
	privateProbeClient = &http.Client{Timeout: 6 * time.Second}
)

func rpcProbeHTTPClient() *http.Client {
	if strings.EqualFold(os.Getenv("ALLOW_PRIVATE_RPC"), "true") {
		return privateProbeClient
	}
	return safeProbeClient
}

func doProbePOST(ctx context.Context, endpoint string, headers map[string]string, payload any, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := rpcProbeHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
		_ = resp.Body.Close()
	}()
	return json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(out)
}

func (h *Handler) syncAndReloadChain(w http.ResponseWriter, ctx context.Context, chainID string) bool {
	if err := chain.SyncChainRegistry(ctx, h.store); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to sync chain registry")
		return false
	}
	if h.onChainReload != nil {
		h.onChainReload(chainID)
	}
	return true
}

func cleanTokenAliases(raw []string, symbol string) []string {
	out := make([]string, 0, len(raw))
	for _, a := range raw {
		if s := strings.ToUpper(strings.TrimSpace(a)); s != "" && s != symbol {
			out = append(out, s)
		}
	}
	return out
}

func (h *Handler) listChainConfigs(w http.ResponseWriter, r *http.Request) {
	chains, err := h.store.ListChainConfigs(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}
	tokens, err := h.store.ListTokenConfigs(r.Context(), "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}

	type tokenItem struct {
		ID               string   `json:"id"`
		ChainID          string   `json:"chain_id"`
		Symbol           string   `json:"symbol"`
		Aliases          []string `json:"aliases"`
		ContractAddress  string   `json:"contract_address"`
		Decimals         uint8    `json:"decimals"`
		IsEnabled        bool     `json:"is_enabled"`
		SortOrder        int      `json:"sort_order"`
		ExplorerTokenURL string   `json:"explorer_token_url,omitempty"`
	}
	type chainItem struct {
		ChainID               string      `json:"chain_id"`
		Name                  string      `json:"name"`
		Family                string      `json:"family"`
		TokenStandard         string      `json:"token_standard"`
		EVMChainID            uint64      `json:"evm_chain_id,omitempty"`
		ExplorerTxBaseURL     string      `json:"explorer_tx_base_url"`
		ExplorerTokenBaseURL  string      `json:"explorer_token_base_url"`
		RPCURLs               []string    `json:"rpc_urls"`
		HasAPIKey             bool        `json:"has_api_key"`
		RequiredConfirmations int         `json:"required_confirmations"`
		ReorgLookbackBlocks   uint64      `json:"reorg_lookback_blocks"`
		MaxScanBlockRange     uint64      `json:"max_scan_block_range"`
		IsEnabled             bool        `json:"is_enabled"`
		ScannerActive         bool        `json:"scanner_active"`
		SortOrder             int         `json:"sort_order"`
		Tokens                []tokenItem `json:"tokens"`
	}

	chainBase := make(map[string]string, len(chains))
	for _, c := range chains {
		chainBase[c.ChainID] = c.ExplorerTokenBaseURL
	}
	toksByChain := make(map[string][]tokenItem, len(chains))
	for _, t := range tokens {
		addr := t.ContractAddress
		exp := ""
		if base := chainBase[t.ChainID]; base != "" && addr != "" {
			exp = base + addr
		}
		aliases := t.Aliases
		if aliases == nil {
			aliases = []string{}
		}
		toksByChain[t.ChainID] = append(toksByChain[t.ChainID], tokenItem{
			ID: t.ID, ChainID: t.ChainID, Symbol: t.Symbol, Aliases: aliases,
			ContractAddress: addr, Decimals: t.Decimals, IsEnabled: t.IsEnabled,
			SortOrder: t.SortOrder, ExplorerTokenURL: exp,
		})
	}

	items := make([]chainItem, 0, len(chains))
	for _, c := range chains {
		urls, toks := c.RPCURLs, toksByChain[c.ChainID]
		if urls == nil {
			urls = []string{}
		}
		if toks == nil {
			toks = []tokenItem{}
		}
		items = append(items, chainItem{
			ChainID: c.ChainID, Name: c.Name, Family: c.Family, TokenStandard: c.TokenStandard,
			EVMChainID: c.EVMChainID, ExplorerTxBaseURL: c.ExplorerTxBaseURL, ExplorerTokenBaseURL: c.ExplorerTokenBaseURL,
			RPCURLs: urls, HasAPIKey: c.APIKeyEnc != "", RequiredConfirmations: c.RequiredConfirmations,
			ReorgLookbackBlocks: c.ReorgLookbackBlocks, MaxScanBlockRange: c.MaxScanBlockRange,
			IsEnabled: c.IsEnabled, ScannerActive: h.activeChainChecker != nil && h.activeChainChecker(c.ChainID),
			SortOrder: c.SortOrder, Tokens: toks,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) createChainConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChainID               string   `json:"chain_id"`
		Name                  string   `json:"name"`
		TokenStandard         string   `json:"token_standard"`
		EVMChainID            uint64   `json:"evm_chain_id"`
		ExplorerTxBaseURL     string   `json:"explorer_tx_base_url"`
		ExplorerTokenBaseURL  string   `json:"explorer_token_base_url"`
		RPCURLs               []string `json:"rpc_urls"`
		RequiredConfirmations int      `json:"required_confirmations"`
		ReorgLookbackBlocks   uint64   `json:"reorg_lookback_blocks"`
		MaxScanBlockRange     uint64   `json:"max_scan_block_range"`
		IsEnabled             bool     `json:"is_enabled"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	cid := strings.ToLower(strings.TrimSpace(req.ChainID))
	if !validChainIDRe.MatchString(cid) {
		writeErr(w, http.StatusBadRequest, "chain_id must be 2-32 lowercase alphanumeric/hyphen/underscore chars starting with a letter")
		return
	}
	if _, err := h.store.GetChainConfig(r.Context(), cid); err == nil {
		writeErr(w, http.StatusConflict, fmt.Sprintf("chain %s already exists", cid))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || req.EVMChainID == 0 {
		writeErr(w, http.StatusBadRequest, "name and positive evm_chain_id are required")
		return
	}
	cleanURLs, err := sanitizeRPCURLs(req.RPCURLs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.IsEnabled && len(cleanURLs) == 0 {
		writeErr(w, http.StatusBadRequest, "at least one RPC URL is required to enable the chain")
		return
	}
	if err := security.ValidateHTTPURL(req.ExplorerTxBaseURL); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid explorer_tx_base_url")
		return
	}
	if err := security.ValidateHTTPURL(req.ExplorerTokenBaseURL); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid explorer_token_base_url")
		return
	}
	std := strings.TrimSpace(req.TokenStandard)
	if std == "" {
		std = "ERC-20"
	}
	confs, lookback, maxRange := req.RequiredConfirmations, req.ReorgLookbackBlocks, req.MaxScanBlockRange
	if confs <= 0 {
		confs = 20
	}
	if lookback == 0 {
		lookback = 25
	}
	if maxRange == 0 {
		maxRange = 200
	}

	cfg := &domain.ChainConfig{
		ChainID: cid, Name: name, Family: string(chain.FamilyEVM), TokenStandard: std,
		EVMChainID: req.EVMChainID, ExplorerTxBaseURL: strings.TrimSpace(req.ExplorerTxBaseURL),
		ExplorerTokenBaseURL: strings.TrimSpace(req.ExplorerTokenBaseURL), RPCURLs: cleanURLs,
		RequiredConfirmations: confs, ReorgLookbackBlocks: lookback, MaxScanBlockRange: maxRange,
		IsEnabled: req.IsEnabled, SortOrder: 100, UpdatedAt: time.Now().UTC(),
	}
	if err := h.store.UpsertChainConfig(r.Context(), cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !h.syncAndReloadChain(w, r.Context(), cfg.ChainID) {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"chain_id": cfg.ChainID, "name": cfg.Name, "is_enabled": cfg.IsEnabled})
}

func (h *Handler) probeTokenContract(w http.ResponseWriter, r *http.Request) {
	chainID := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "chain_id")))
	cfg, err := h.store.GetChainConfig(r.Context(), chainID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "chain config not found")
		return
	}
	var req struct {
		ContractAddress string `json:"contract_address"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil || strings.TrimSpace(req.ContractAddress) == "" {
		writeErr(w, http.StatusBadRequest, "contract_address is required")
		return
	}
	normAddr, err := chain.NormalizeAddressByFamily(chain.Family(cfg.Family), req.ContractAddress)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid address for %s: %v", cfg.Name, err))
		return
	}
	if len(cfg.RPCURLs) == 0 {
		writeErr(w, http.StatusBadRequest, "please configure at least one RPC URL for this chain first")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var (
		sym      string
		decimals uint8
		probeErr error
	)
	switch cfg.Family {
	case string(chain.FamilyEVM):
		sym, decimals, probeErr = probeABIToken(
			func() (string, error) { return evmEthCall(ctx, cfg.RPCURLs[0], normAddr, "0x313ce567") },
			func() (string, error) { return evmEthCall(ctx, cfg.RPCURLs[0], normAddr, "0x95d89b41") },
		)
	case string(chain.FamilyTron):
		apiKey := ""
		if cfg.APIKeyEnc != "" {
			if plain, decErr := security.DecryptAESGCM(h.masterKey, cfg.APIKeyEnc); decErr == nil {
				apiKey = string(plain)
			}
		}
		sym, decimals, probeErr = probeABIToken(
			func() (string, error) { return tronConstantCall(ctx, cfg.RPCURLs[0], apiKey, normAddr, "decimals()") },
			func() (string, error) { return tronConstantCall(ctx, cfg.RPCURLs[0], apiKey, normAddr, "symbol()") },
		)
	case string(chain.FamilySolana):
		sym, decimals, probeErr = probeSolanaToken(ctx, cfg.RPCURLs[0], normAddr)
	default:
		writeErr(w, http.StatusBadRequest, "unsupported chain family")
		return
	}
	if probeErr != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("failed to read contract metadata via RPC: %v", probeErr))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"contract_address": normAddr, "symbol": sym, "decimals": decimals})
}

func probeABIToken(getDecimals, getSymbol func() (string, error)) (string, uint8, error) {
	decHex, err := getDecimals()
	if err != nil {
		return "", 0, fmt.Errorf("decimals(): %w", err)
	}
	decVal, ok := new(big.Int).SetString(strings.TrimPrefix(strings.TrimSpace(decHex), "0x"), 16)
	if !ok || decVal.Sign() <= 0 || !decVal.IsUint64() || decVal.Uint64() > 18 {
		return "", 0, fmt.Errorf("unexpected decimals value: %q", decHex)
	}
	symHex, err := getSymbol()
	if err != nil {
		return "", 0, fmt.Errorf("symbol(): %w", err)
	}
	sym := decodeABIString(symHex)
	if sym == "" {
		return "", 0, fmt.Errorf("could not decode symbol() response")
	}
	return strings.ToUpper(sym), uint8(decVal.Uint64()), nil
}

func evmEthCall(ctx context.Context, rpcURL, to, data string) (string, error) {
	var rpcResp struct {
		Result string `json:"result"`
		Error  *struct{ Message string `json:"message"` } `json:"error"`
	}
	err := doProbePOST(ctx, rpcURL, nil, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "eth_call",
		"params": []any{map[string]string{"to": to, "data": data}, "latest"},
	}, &rpcResp)
	if err != nil {
		return "", err
	}
	if rpcResp.Error != nil {
		return "", fmt.Errorf("rpc error: %s", rpcResp.Error.Message)
	}
	if rpcResp.Result == "" || rpcResp.Result == "0x" {
		return "", fmt.Errorf("empty result (not a valid ERC-20 contract?)")
	}
	return rpcResp.Result, nil
}

func tronConstantCall(ctx context.Context, rpcURL, apiKey, contractAddr, fnSig string) (string, error) {
	var headers map[string]string
	if apiKey != "" {
		headers = map[string]string{"TRON-PRO-API-KEY": apiKey}
	}
	var trResp struct {
		ConstantResult []string `json:"constant_result"`
	}
	err := doProbePOST(ctx, strings.TrimRight(rpcURL, "/")+"/wallet/triggerconstantcontract", headers, map[string]any{
		"owner_address": contractAddr, "contract_address": contractAddr, "function_selector": fnSig, "visible": true,
	}, &trResp)
	if err != nil {
		return "", err
	}
	if len(trResp.ConstantResult) == 0 || trResp.ConstantResult[0] == "" {
		return "", fmt.Errorf("empty constant_result")
	}
	return trResp.ConstantResult[0], nil
}

func probeSolanaToken(ctx context.Context, rpcURL, mintAddr string) (string, uint8, error) {
	var rpcResp struct {
		Result *struct {
			Value *struct {
				Data struct {
					Parsed struct {
						Type string `json:"type"`
						Info struct {
							Decimals   uint8 `json:"decimals"`
							Extensions []struct {
								Extension string `json:"extension"`
								State     struct{ Symbol string `json:"symbol"` } `json:"state"`
							} `json:"extensions"`
						} `json:"info"`
					} `json:"parsed"`
				} `json:"data"`
			} `json:"value"`
		} `json:"result"`
		Error *struct{ Message string `json:"message"` } `json:"error"`
	}
	err := doProbePOST(ctx, rpcURL, nil, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "getAccountInfo",
		"params": []any{mintAddr, map[string]any{"encoding": "jsonParsed", "commitment": "confirmed"}},
	}, &rpcResp)
	if err != nil {
		return "", 0, err
	}
	if rpcResp.Error != nil {
		return "", 0, fmt.Errorf("rpc error: %s", rpcResp.Error.Message)
	}
	if rpcResp.Result == nil || rpcResp.Result.Value == nil || rpcResp.Result.Value.Data.Parsed.Type != "mint" {
		return "", 0, fmt.Errorf("account is not a valid SPL token mint")
	}
	info := rpcResp.Result.Value.Data.Parsed.Info
	if info.Decimals == 0 || info.Decimals > 18 {
		return "", 0, fmt.Errorf("unexpected decimals value: %d", info.Decimals)
	}
	sym := ""
	for _, ext := range info.Extensions {
		if ext.Extension == "tokenMetadata" && strings.TrimSpace(ext.State.Symbol) != "" {
			sym = strings.ToUpper(strings.TrimSpace(ext.State.Symbol))
			break
		}
	}
	if sym == "" {
		sym = map[string]string{
			"EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v": "USDC",
			"Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB": "USDT",
			"2b1kV6DkPAnxd5ixfnxCpjxmKwqjjaYmCZfHsFu24GXo": "PYUSD",
			"USDSwr9ApdHk5bvJKMjzff41FfuX8bSxdKcR81vTwcA":  "USDS",
			"9zNQRsGLjNKwCUU5Gq5LR8beUCPzQMVMqKAi3SSZh54u": "FDUSD",
			"HzwqbKZw8HxMN6bF2yFZNrht3c2iXXzpKcFu7uBEDKtr": "EURC",
		}[mintAddr]
	}
	return sym, info.Decimals, nil
}

func decodeABIString(hexStr string) string {
	raw, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(hexStr), "0x"))
	if err != nil || len(raw) == 0 {
		return ""
	}
	if len(raw) >= 64 {
		offBig, lenBig := new(big.Int).SetBytes(raw[:32]), new(big.Int).SetBytes(raw[32:64])
		if offBig.IsUint64() && offBig.Uint64() == 32 && lenBig.IsUint64() {
			if strLen := lenBig.Uint64(); strLen > 0 && strLen <= 64 && uint64(len(raw)) >= 64+strLen {
				return strings.TrimSpace(string(raw[64 : 64+strLen]))
			}
		}
	}
	return strings.TrimSpace(string(bytes.TrimRight(raw, "\x00")))
}

func (h *Handler) updateChainConfig(w http.ResponseWriter, r *http.Request) {
	chainID := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "chain_id")))
	cfg, err := h.store.GetChainConfig(r.Context(), chainID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "chain config not found")
		return
	}
	var req struct {
		IsEnabled             *bool    `json:"is_enabled"`
		RPCURLs               []string `json:"rpc_urls"`
		RPCURLsSet            bool     `json:"rpc_urls_set"`
		APIKey                *string  `json:"api_key"`
		RequiredConfirmations *int     `json:"required_confirmations"`
		ReorgLookbackBlocks   *uint64  `json:"reorg_lookback_blocks"`
		MaxScanBlockRange     *uint64  `json:"max_scan_block_range"`
		SortOrder             *int     `json:"sort_order"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.RPCURLs != nil || req.RPCURLsSet {
		cleanURLs, err := sanitizeRPCURLs(req.RPCURLs)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		cfg.RPCURLs = cleanURLs
	}
	if req.APIKey != nil {
		if trimmed := strings.TrimSpace(*req.APIKey); trimmed == "" {
			cfg.APIKeyEnc = ""
		} else if enc, err := security.EncryptAESGCM(h.masterKey, []byte(trimmed)); err != nil {
			writeErr(w, http.StatusInternalServerError, "encrypt error")
			return
		} else {
			cfg.APIKeyEnc = enc
		}
	}
	if req.RequiredConfirmations != nil {
		if *req.RequiredConfirmations < 1 || *req.RequiredConfirmations > 500 {
			writeErr(w, http.StatusBadRequest, "required_confirmations must be between 1 and 500")
			return
		}
		cfg.RequiredConfirmations = *req.RequiredConfirmations
	}
	if req.ReorgLookbackBlocks != nil {
		if *req.ReorgLookbackBlocks < 1 || *req.ReorgLookbackBlocks > 1000 {
			writeErr(w, http.StatusBadRequest, "reorg_lookback_blocks must be between 1 and 1000")
			return
		}
		cfg.ReorgLookbackBlocks = *req.ReorgLookbackBlocks
	}
	if req.MaxScanBlockRange != nil {
		if *req.MaxScanBlockRange < 1 || *req.MaxScanBlockRange > 5000 {
			writeErr(w, http.StatusBadRequest, "max_scan_block_range must be between 1 and 5000")
			return
		}
		cfg.MaxScanBlockRange = *req.MaxScanBlockRange
	}
	if req.SortOrder != nil {
		cfg.SortOrder = *req.SortOrder
	}
	if req.IsEnabled != nil {
		if *req.IsEnabled && len(cfg.RPCURLs) == 0 {
			writeErr(w, http.StatusBadRequest, "at least one RPC URL is required before enabling this chain")
			return
		}
		cfg.IsEnabled = *req.IsEnabled
	}
	cfg.UpdatedAt = time.Now().UTC()
	if err := h.store.UpsertChainConfig(r.Context(), cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !h.syncAndReloadChain(w, r.Context(), cfg.ChainID) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"chain_id": cfg.ChainID, "is_enabled": cfg.IsEnabled,
		"scanner_active": h.activeChainChecker != nil && h.activeChainChecker(cfg.ChainID),
		"rpc_urls":       cfg.RPCURLs,
	})
}

func (h *Handler) testChainRPC(w http.ResponseWriter, r *http.Request) {
	chainID := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "chain_id")))
	cfg, err := h.store.GetChainConfig(r.Context(), chainID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "chain config not found")
		return
	}
	var req struct {
		RPCURLs []string `json:"rpc_urls"`
		APIKey  *string  `json:"api_key"`
	}
	_ = httputil.DecodeJSON(w, r, &req, 32<<10)

	urls := cfg.RPCURLs
	if len(req.RPCURLs) > 0 {
		cleaned, err := sanitizeRPCURLs(req.RPCURLs)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		urls = cleaned
	}
	if len(urls) == 0 {
		writeErr(w, http.StatusBadRequest, "no RPC URLs provided")
		return
	}

	apiKey := ""
	if req.APIKey != nil {
		apiKey = strings.TrimSpace(*req.APIKey)
	} else if cfg.APIKeyEnc != "" {
		if plain, decErr := security.DecryptAESGCM(h.masterKey, cfg.APIKeyEnc); decErr == nil {
			apiKey = string(plain)
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	start := time.Now()

	probeCfg := *cfg
	probeCfg.RPCURLs = urls
	sc, rpcErr := scanner.BuildChainScannerWithAPIKey(&probeCfg, apiKey)
	var latest uint64
	if rpcErr == nil && sc != nil {
		latest, rpcErr = sc.GetLatestBlock(ctx)
	}
	latencyMs := time.Since(start).Milliseconds()
	if rpcErr != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "latency_ms": latencyMs, "error": rpcErr.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "latest_block": latest, "latency_ms": latencyMs})
}

func (h *Handler) createTokenConfig(w http.ResponseWriter, r *http.Request) {
	chainID := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "chain_id")))
	if _, err := h.store.GetChainConfig(r.Context(), chainID); err != nil {
		writeErr(w, http.StatusNotFound, "chain config not found")
		return
	}
	var req struct {
		Symbol          string   `json:"symbol"`
		Aliases         []string `json:"aliases"`
		ContractAddress string   `json:"contract_address"`
		Decimals        uint8    `json:"decimals"`
		IsEnabled       *bool    `json:"is_enabled"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	sym := strings.ToUpper(strings.TrimSpace(req.Symbol))
	if sym == "" || len(sym) > 16 || req.Decimals == 0 || req.Decimals > 18 {
		writeErr(w, http.StatusBadRequest, "valid token symbol (1-16 chars) and decimals (1-18) are required")
		return
	}
	normAddr, err := chain.NormalizeAddress(chainID, req.ContractAddress)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid contract address for %s: %v", chainID, err))
		return
	}
	tid, err := security.RandomHex(8)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "entropy error")
		return
	}
	now := time.Now().UTC()
	tok := &domain.TokenConfig{
		ID: "tok_" + tid, ChainID: chainID, Symbol: sym, Aliases: cleanTokenAliases(req.Aliases, sym),
		ContractAddress: normAddr, Decimals: req.Decimals, IsEnabled: req.IsEnabled == nil || *req.IsEnabled,
		SortOrder: 50, CreatedAt: now, UpdatedAt: now,
	}
	if err := h.store.CreateTokenConfig(r.Context(), tok); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if !h.syncAndReloadChain(w, r.Context(), chainID) {
		return
	}
	writeJSON(w, http.StatusCreated, tok)
}

func (h *Handler) updateTokenConfig(w http.ResponseWriter, r *http.Request) {
	tok, err := h.store.GetTokenConfigByID(r.Context(), chi.URLParam(r, "token_id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "token config not found")
		return
	}
	var req struct {
		IsEnabled *bool    `json:"is_enabled"`
		Decimals  *uint8   `json:"decimals"`
		Aliases   []string `json:"aliases"`
		SortOrder *int     `json:"sort_order"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.IsEnabled != nil {
		tok.IsEnabled = *req.IsEnabled
	}
	if req.Decimals != nil {
		if *req.Decimals == 0 || *req.Decimals > 18 {
			writeErr(w, http.StatusBadRequest, "decimals must be between 1 and 18")
			return
		}
		tok.Decimals = *req.Decimals
	}
	if req.Aliases != nil {
		tok.Aliases = cleanTokenAliases(req.Aliases, tok.Symbol)
	}
	if req.SortOrder != nil {
		tok.SortOrder = *req.SortOrder
	}
	tok.UpdatedAt = time.Now().UTC()
	if err := h.store.UpdateTokenConfig(r.Context(), tok); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if !h.syncAndReloadChain(w, r.Context(), tok.ChainID) {
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

func (h *Handler) deleteTokenConfig(w http.ResponseWriter, r *http.Request) {
	tok, err := h.store.GetTokenConfigByID(r.Context(), chi.URLParam(r, "token_id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "token config not found")
		return
	}
	if err := h.store.DeleteTokenConfig(r.Context(), tok.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !h.syncAndReloadChain(w, r.Context(), tok.ChainID) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func sanitizeRPCURLs(raw []string) ([]string, error) {
	allowPrivate := strings.EqualFold(os.Getenv("ALLOW_PRIVATE_RPC"), "true")
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		s := strings.TrimSpace(item)
		if s == "" {
			continue
		}
		if allowPrivate {
			u, err := url.Parse(s)
			if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
				return nil, fmt.Errorf("invalid RPC URL: %s", s)
			}
		} else if err := security.ValidateWebhookURL(s, true); err != nil {
			return nil, fmt.Errorf("invalid or restricted RPC URL %s: %w", s, err)
		}
		if _, dup := seen[s]; !dup {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out, nil
}
