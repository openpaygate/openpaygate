package tron

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/scanner"
)

func init() {
	scanner.RegisterBuilder(string(chain.FamilyTron), func(cc *domain.ChainConfig, apiKey string) (domain.ChainScanner, error) {
		return NewScanner(cc.RPCURLs, apiKey)
	})
}

const (
	tronInitialLookback = 30 * time.Minute
	tronOverlapWindow   = 60 * time.Second
	tronMaxPagesPerScan = 20
)

type txBlockInfo struct {
	blockNumber uint64
	blockHash   string
}

type Scanner struct {
	rpc        *scanner.RPCClient
	tokens     []chain.TokenMeta
	txCache    *scanner.LRUCache[string, txBlockInfo]
	lastSeenTS *scanner.LRUCache[string, int64]
}

func NewScanner(rpcURLs []string, apiKey string) (*Scanner, error) {
	meta, ok := chain.GetChain("tron")
	if !ok {
		return nil, fmt.Errorf("tron chain metadata missing")
	}
	var tokens []chain.TokenMeta
	for _, tm := range meta.Tokens {
		if tm.IsEnabled && tm.ContractAddress != "" {
			tokens = append(tokens, tm)
		}
	}
	var headers map[string]string
	if k := strings.TrimSpace(apiKey); k != "" {
		headers = map[string]string{"TRON-PRO-API-KEY": k}
	}
	return &Scanner{
		rpc:        scanner.NewRPCClient(rpcURLs, 12*time.Second, headers),
		tokens:     tokens,
		txCache:    scanner.NewLRUCache[string, txBlockInfo](5000),
		lastSeenTS: scanner.NewLRUCache[string, int64](4096),
	}, nil
}

func (s *Scanner) ChainID() string { return "tron" }

func (s *Scanner) GetLatestBlock(ctx context.Context) (uint64, error) {
	var resp struct {
		BlockHeader struct {
			RawData struct {
				Number uint64 `json:"number"`
			} `json:"raw_data"`
		} `json:"block_header"`
	}
	if err := s.rpc.DoJSON(ctx, "POST", "/wallet/getnowblock", map[string]any{}, &resp); err != nil {
		return 0, err
	}
	if resp.BlockHeader.RawData.Number == 0 {
		return 0, fmt.Errorf("tron getnowblock returned block 0")
	}
	return resp.BlockHeader.RawData.Number, nil
}

func (s *Scanner) ScanBlockRange(ctx context.Context, fromBlock, toBlock uint64, watchAddresses []string) ([]domain.TransferEvent, error) {
	if len(watchAddresses) == 0 || len(s.tokens) == 0 {
		return nil, nil
	}
	var out []domain.TransferEvent
	now := time.Now().UTC()

	for _, addr := range watchAddresses {
		for _, tm := range s.tokens {
			tsKey := addr + ":" + tm.ContractAddress
			minTS := s.getMinTimestamp(tsKey, now)

			var (
				maxTS       int64
				fingerprint string
				txLogSeq    = make(map[string]uint32)
			)
			for page := 0; page < tronMaxPagesPerScan; page++ {
				path := fmt.Sprintf(
					"/v1/accounts/%s/transactions/trc20?only_to=true&limit=50&contract_address=%s&min_timestamp=%d",
					addr, tm.ContractAddress, minTS,
				)
				if fingerprint != "" {
					path += "&fingerprint=" + url.QueryEscape(fingerprint)
				}
				var resp struct {
					Success *bool  `json:"success"`
					Error   string `json:"error"`
					Data    []struct {
						TransactionID  string `json:"transaction_id"`
						Type           string `json:"type"`
						BlockTimestamp int64  `json:"block_timestamp"`
						From           string `json:"from"`
						To             string `json:"to"`
						Value          string `json:"value"`
					} `json:"data"`
					Meta struct {
						Fingerprint string `json:"fingerprint"`
					} `json:"meta"`
				}
				if err := s.rpc.DoJSON(ctx, "GET", path, nil, &resp); err != nil {
					return nil, err
				}
				if (resp.Success != nil && !*resp.Success) || resp.Error != "" {
					return nil, fmt.Errorf("trongrid error: %s", resp.Error)
				}

				for _, item := range resp.Data {
					// P0-1: Reject non-Transfer TRC-20 events (especially Approval spoofing!).
					if item.Type != "" && !strings.EqualFold(item.Type, "Transfer") {
						continue
					}

					info, cached := s.txCache.Get(item.TransactionID)
					if !cached {
						blkNum, blkHash, reverted, err := s.GetTxStatus(ctx, item.TransactionID)
						if err != nil {
							// Abort without advancing lastSeenTS so transient RPC errors never drop payments.
							return nil, fmt.Errorf("tron GetTxStatus(%s): %w", item.TransactionID, err)
						}
						if reverted || blkNum == 0 {
							continue
						}
						info = txBlockInfo{blockNumber: blkNum, blockHash: blkHash}
						s.txCache.Put(item.TransactionID, info)
					}

					if info.blockNumber < fromBlock || info.blockNumber > toBlock {
						continue
					}
					if item.BlockTimestamp > maxTS {
						maxTS = item.BlockTimestamp
					}

					logIdx := txLogSeq[item.TransactionID]
					txLogSeq[item.TransactionID] = logIdx + 1

					out = append(out, domain.TransferEvent{
						Chain:       "tron",
						Asset:       tm.Symbol,
						TxHash:      item.TransactionID,
						LogIndex:    logIdx,
						BlockNumber: info.blockNumber,
						BlockHash:   info.blockHash,
						FromAddress: item.From,
						ToAddress:   item.To,
						AmountRaw:   item.Value,
						Decimals:    tm.Decimals,
						Timestamp:   item.BlockTimestamp / 1000,
					})
				}

				if resp.Meta.Fingerprint == "" || len(resp.Data) == 0 {
					break
				}
				fingerprint = resp.Meta.Fingerprint
			}

			if maxTS > 0 {
				s.advanceLastSeenTS(tsKey, maxTS)
			}
		}
	}
	return out, nil
}

func (s *Scanner) getMinTimestamp(key string, now time.Time) int64 {
	if ts, ok := s.lastSeenTS.Get(key); ok && ts > 0 {
		minTS := ts - tronOverlapWindow.Milliseconds()
		if minTS > 0 {
			return minTS
		}
	}
	return now.Add(-tronInitialLookback).UnixMilli()
}

func (s *Scanner) advanceLastSeenTS(key string, ts int64) {
	if prev, ok := s.lastSeenTS.Get(key); !ok || ts > prev {
		s.lastSeenTS.Put(key, ts)
	}
}

func (s *Scanner) GetTxStatus(ctx context.Context, txHash string) (uint64, string, bool, error) {
	var resp struct {
		ID          string `json:"id"`
		BlockNumber uint64 `json:"blockNumber"`
		Receipt     struct {
			Result string `json:"result"`
		} `json:"receipt"`
	}
	if err := s.rpc.DoJSON(ctx, "POST", "/wallet/gettransactioninfobyid", map[string]string{"value": txHash}, &resp); err != nil {
		return 0, "", false, err
	}
	if resp.ID == "" || resp.BlockNumber == 0 {
		return 0, "", false, domain.ErrNotFound
	}
	reverted := resp.Receipt.Result != "" && strings.ToUpper(resp.Receipt.Result) != "SUCCESS"
	var blockHash string
	if !reverted {
		blockHash = s.lookupBlockHash(ctx, resp.BlockNumber)
	}
	return resp.BlockNumber, blockHash, reverted, nil
}

func (s *Scanner) lookupBlockHash(ctx context.Context, blockNum uint64) string {
	// Always fetch canonical blockID without stale caching so reorg blockHash mismatches are detected.
	var resp struct {
		BlockID string `json:"blockID"`
	}
	if err := s.rpc.DoJSON(ctx, "POST", "/wallet/getblockbynum", map[string]uint64{"num": blockNum}, &resp); err != nil {
		return ""
	}
	return resp.BlockID
}
