package solana

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

func TestSolanaScanner_ScanBlockRangeAndCaches(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_RPC", "true")
	const (
		merchantOwner = "7xKXtg2CW87d97TXJSDpbD5jBkheTqA83TZRuJosgAsU"
		merchantATA   = "9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin"
		senderOwner   = "3yFwqXBfZY4jBVUafQ1YEXw189y2dN3V5KQq9uzBDycu"
		usdcMint      = "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
		usdtMint      = "Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB"
		sigUSDC       = "5VERv8NMvzbJMEkV8xnrLkEaWRtSz9CosKDYjCJjBRnbJLgp8uirBgmQpjKhoR4tjF3ZpRzrFmBV6UjKdiSZkQUW"
		sigNewATA     = "4sGjMW1sUnHzSxGspuhpqLDx6wiyjNtZAMdL4VZHirAnRqrdcZVW222222222222222222222222222222222222"
		sigFailed     = "3sGjMW1sUnHzSxGspuhpqLDx6wiyjNtZAMdL4VZHirAnRqrdcZVW333333333333333333333333333333333333"
	)

	var (
		getTxCalls  atomic.Int32
		getATACalls atomic.Int32
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string            `json:"method"`
			Params []json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch req.Method {
		case "getSlot":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": 300050})

		case "getTokenAccountsByOwner":
			getATACalls.Add(1)
			var filter struct {
				Mint string `json:"mint"`
			}
			_ = json.Unmarshal(req.Params[1], &filter)
			if filter.Mint == usdcMint {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      1,
					"result": map[string]any{
						"value": []map[string]any{{"pubkey": merchantATA}},
					},
				})
			} else {
				// Simulate merchant has no USDT ATA yet before first payment
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      1,
					"result":  map[string]any{"value": []any{}},
				})
			}

		case "getSignaturesForAddress":
			var addr string
			_ = json.Unmarshal(req.Params[0], &addr)
			switch addr {
			case merchantATA:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      1,
					"result": []map[string]any{
						{"signature": sigFailed, "slot": 300012, "err": map[string]any{"InstructionError": []any{0, "Custom"}}},
						{"signature": sigUSDC, "slot": 300010, "err": nil},
						{"signature": "old_sig_outside_range", "slot": 299990, "err": nil},
					},
				})
			case merchantOwner:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      1,
					"result": []map[string]any{
						{"signature": sigNewATA, "slot": 300015, "err": nil},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": []any{}})
			}

		case "getTransaction":
			getTxCalls.Add(1)
			var sig string
			_ = json.Unmarshal(req.Params[0], &sig)
			switch sig {
			case sigUSDC:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      1,
					"result": map[string]any{
						"slot":      300010,
						"blockTime": 1730000100,
						"transaction": map[string]any{
							"message": map[string]any{
								"accountKeys": []map[string]any{{"pubkey": senderOwner}},
							},
						},
						"meta": map[string]any{
							"err": nil,
							"preTokenBalances": []map[string]any{
								{
									"accountIndex":  1,
									"mint":          usdcMint,
									"owner":         senderOwner,
									"uiTokenAmount": map[string]any{"amount": "50000000", "decimals": 6},
								},
								{
									"accountIndex":  2,
									"mint":          usdcMint,
									"owner":         merchantOwner,
									"uiTokenAmount": map[string]any{"amount": "1000000", "decimals": 6},
								},
							},
							"postTokenBalances": []map[string]any{
								{
									"accountIndex":  1,
									"mint":          usdcMint,
									"owner":         senderOwner,
									"uiTokenAmount": map[string]any{"amount": "39950000", "decimals": 6},
								},
								{
									"accountIndex":  2,
									"mint":          usdcMint,
									"owner":         merchantOwner,
									"uiTokenAmount": map[string]any{"amount": "11050000", "decimals": 6},
								},
							},
						},
					},
				})
			case sigNewATA:
				// First-time ATA creation: absent in preTokenBalances, created with 25.5 USDT in postTokenBalances
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      1,
					"result": map[string]any{
						"slot":      300015,
						"blockTime": 1730000200,
						"transaction": map[string]any{
							"message": map[string]any{
								"accountKeys": []map[string]any{{"pubkey": senderOwner}},
							},
						},
						"meta": map[string]any{
							"err": nil,
							"preTokenBalances": []map[string]any{
								{
									"accountIndex":  1,
									"mint":          usdtMint,
									"owner":         senderOwner,
									"uiTokenAmount": map[string]any{"amount": "100000000", "decimals": 6},
								},
							},
							"postTokenBalances": []map[string]any{
								{
									"accountIndex":  1,
									"mint":          usdtMint,
									"owner":         senderOwner,
									"uiTokenAmount": map[string]any{"amount": "74500000", "decimals": 6},
								},
								{
									"accountIndex":  3,
									"mint":          usdtMint,
									"owner":         merchantOwner,
									"uiTokenAmount": map[string]any{"amount": "25500000", "decimals": 6},
								},
							},
						},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": nil})
			}

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	sc, err := NewScanner([]string{srv.URL})
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}

	latest, err := sc.GetLatestBlock(context.Background())
	if err != nil || latest != 300050 {
		t.Fatalf("expected latest slot 300050, got %d err=%v", latest, err)
	}

	evs, err := sc.ScanBlockRange(context.Background(), 300000, 300020, []string{merchantOwner})
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	if len(evs) != 2 {
		t.Fatalf("expected 2 events (USDC + new-ATA USDT), got %d: %+v", len(evs), evs)
	}

	bySig := map[string]int{}
	for i, ev := range evs {
		bySig[ev.TxHash] = i
	}

	usdcEv := evs[bySig[sigUSDC]]
	if usdcEv.Chain != "solana" || usdcEv.Asset != "USDC" || usdcEv.AmountRaw != "10050000" || usdcEv.FromAddress != senderOwner || usdcEv.ToAddress != merchantOwner || usdcEv.BlockNumber != 300010 || usdcEv.LogIndex != 2 {
		t.Fatalf("unexpected USDC event: %+v", usdcEv)
	}

	usdtEv := evs[bySig[sigNewATA]]
	if usdtEv.Chain != "solana" || usdtEv.Asset != "USDT" || usdtEv.AmountRaw != "25500000" || usdtEv.FromAddress != senderOwner || usdtEv.ToAddress != merchantOwner || usdtEv.BlockNumber != 300015 || usdtEv.LogIndex != 3 {
		t.Fatalf("unexpected USDT event: %+v", usdtEv)
	}

	if got := getTxCalls.Load(); got != 2 {
		t.Fatalf("expected 2 getTransaction calls (failed tx skipped), got %d", got)
	}
	ataCallsAfterFirst := getATACalls.Load()

	// Second scan on same range should hit both ATA cache and txCache
	evs2, err := sc.ScanBlockRange(context.Background(), 300000, 300020, []string{merchantOwner})
	if err != nil {
		t.Fatalf("second scan failed: %v", err)
	}
	if len(evs2) != 2 {
		t.Fatalf("expected 2 cached events on second scan, got %d", len(evs2))
	}
	if got := getTxCalls.Load(); got != 2 {
		t.Fatalf("expected txCache hit (still 2 getTransaction calls), got %d", got)
	}
	if got := getATACalls.Load(); got != ataCallsAfterFirst {
		t.Fatalf("expected ataCache hit (still %d getTokenAccountsByOwner calls), got %d", ataCallsAfterFirst, got)
	}
}

func TestSolanaScanner_GetTxStatus(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_RPC", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string            `json:"method"`
			Params []json.RawMessage `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")

		var sigs []string
		_ = json.Unmarshal(req.Params[0], &sigs)
		switch sigs[0] {
		case "sig_ok":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"result": map[string]any{
					"value": []any{
						map[string]any{"slot": 300100, "err": nil, "confirmationStatus": "finalized"},
					},
				},
			})
		case "sig_err":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"result": map[string]any{
					"value": []any{
						map[string]any{"slot": 300101, "err": "AccountNotFound", "confirmationStatus": "confirmed"},
					},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"result":  map[string]any{"value": []any{nil}},
			})
		}
	}))
	defer srv.Close()

	sc, err := NewScanner([]string{srv.URL})
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}

	slot, _, reverted, err := sc.GetTxStatus(context.Background(), "sig_ok")
	if err != nil || reverted || slot != 300100 {
		t.Fatalf("expected confirmed slot 300100, got slot=%d reverted=%v err=%v", slot, reverted, err)
	}

	slot, _, reverted, err = sc.GetTxStatus(context.Background(), "sig_err")
	if err != nil || !reverted || slot != 300101 {
		t.Fatalf("expected reverted slot 300101, got slot=%d reverted=%v err=%v", slot, reverted, err)
	}

	slot, _, reverted, err = sc.GetTxStatus(context.Background(), "sig_missing")
	if !errors.Is(err, domain.ErrNotFound) || reverted || slot != 0 {
		t.Fatalf("expected missing tx to return domain.ErrNotFound, got slot=%d reverted=%v err=%v", slot, reverted, err)
	}
}
