package evm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEVMScanner_ScanLogsAndGetTxStatus(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_RPC", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "eth_blockNumber":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": "0x3e8"})
		case "eth_getLogs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"result": []map[string]any{
					{
						"address":         "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913",
						"topics":          []string{erc20TransferTopic0, "0x0000000000000000000000002222222222222222222222222222222222222222", "0x0000000000000000000000001111111111111111111111111111111111111111"},
						"data":            "0x0000000000000000000000000000000000000000000000000000000000989680", // 10_000_000 (10 USDC)
						"blockNumber":     "0x3e9",
						"blockHash":       "0x0000000000000000000000000000000000000000000000000000000000abc123",
						"transactionHash": "0x0000000000000000000000000000000000000000000000000000000000000001",
						"logIndex":        "0x2",
						"removed":         false,
					},
				},
			})
		case "eth_getTransactionReceipt":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"result": map[string]any{
					"blockNumber": "0x3e9",
					"blockHash":   "0x0000000000000000000000000000000000000000000000000000000000abc123",
					"status":      "0x1",
				},
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	sc, err := NewScanner("base", []string{srv.URL})
	if err != nil {
		t.Fatalf("new evm scanner: %v", err)
	}

	latest, err := sc.GetLatestBlock(context.Background())
	if err != nil || latest != 1000 {
		t.Fatalf("expected latest block 1000, got %d (err=%v)", latest, err)
	}

	evs, err := sc.ScanBlockRange(context.Background(), 1000, 1005, []string{"0x1111111111111111111111111111111111111111"})
	if err != nil {
		t.Fatalf("scan logs: %v", err)
	}
	if len(evs) != 1 || evs[0].AmountRaw != "10000000" || evs[0].LogIndex != 2 || evs[0].Asset != "USDC" {
		t.Fatalf("unexpected parsed event: %+v", evs)
	}

	const wantBlockHash = "0x0000000000000000000000000000000000000000000000000000000000abc123"
	blkNum, blkHash, reverted, err := sc.GetTxStatus(context.Background(), "0x0000000000000000000000000000000000000000000000000000000000000001")
	if err != nil || blkNum != 1001 || blkHash != wantBlockHash || reverted {
		t.Fatalf("unexpected tx status: blk=%d hash=%s reverted=%v err=%v", blkNum, blkHash, reverted, err)
	}
}

func TestEVMScanner_VerifiesChainIDPerEndpoint(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_RPC", "true")
	primaryFail := false
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if primaryFail {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var req struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "eth_chainId":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": "0x2105"}) // Base 8453
		case "eth_blockNumber":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": "0x64"})
		}
	}))
	defer primary.Close()

	wrongBackup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "eth_chainId":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": "0x1"}) // Wrong: Ethereum mainnet
		case "eth_blockNumber":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": "0x999"})
		}
	}))
	defer wrongBackup.Close()

	sc, err := NewScanner("base", []string{primary.URL, wrongBackup.URL})
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}
	// Primary succeeds and caches its own chainId verification.
	if blk, err := sc.GetLatestBlock(context.Background()); err != nil || blk != 100 {
		t.Fatalf("expected primary block 100, got %d err=%v", blk, err)
	}
	// Primary fails -> failover to wrongBackup -> MUST detect chainId mismatch instead of trusting primary's cached verification.
	primaryFail = true
	if _, err := sc.GetLatestBlock(context.Background()); err == nil {
		t.Fatalf("expected chainId mismatch error after failing over to wrong-network backup RPC")
	}
}
