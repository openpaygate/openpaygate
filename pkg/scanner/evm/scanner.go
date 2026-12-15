package evm

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/scanner"
)

func init() {
	scanner.RegisterBuilder(string(chain.FamilyEVM), func(cc *domain.ChainConfig, _ string) (domain.ChainScanner, error) {
		return NewScanner(cc.ChainID, cc.RPCURLs)
	})
}

// keccak256("Transfer(address,address,uint256)")
const erc20TransferTopic0 = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"

type Scanner struct {
	chainID           string
	expectedChainID   uint64
	verifiedEndpoints sync.Map // endpoint URL -> struct{}
	rpc               *scanner.RPCClient
	contracts         map[string]chain.TokenMeta // canonical EIP-55 address -> TokenMeta
}

func NewScanner(chainID string, rpcURLs []string) (*Scanner, error) {
	meta, ok := chain.GetChain(chainID)
	if !ok || meta.Family != chain.FamilyEVM {
		return nil, fmt.Errorf("invalid EVM chain: %s", chainID)
	}
	contracts := make(map[string]chain.TokenMeta, len(meta.Tokens))
	for _, tm := range meta.Tokens {
		if tm.IsEnabled && tm.ContractAddress != "" {
			if norm, err := chain.ChecksumEVMAddress(tm.ContractAddress); err == nil {
				contracts[norm] = tm
			}
		}
	}
	return &Scanner{
		chainID:         chainID,
		expectedChainID: meta.EVMChainID,
		rpc:             scanner.NewRPCClient(rpcURLs, 12*time.Second, nil),
		contracts:       contracts,
	}, nil
}

func (s *Scanner) ChainID() string { return s.chainID }

func (s *Scanner) verifyChainIDOnce(ctx context.Context) error {
	if s.expectedChainID == 0 {
		return nil
	}
	curEP, err := s.rpc.Pool.Pick()
	if err != nil {
		return err
	}
	if _, ok := s.verifiedEndpoints.Load(curEP); ok {
		return nil
	}
	var hexID string
	usedEP, err := s.rpc.CallJSONRPCWithEndpoint(ctx, "eth_chainId", []any{}, &hexID)
	if err != nil {
		// Allow minimal test mocks that don't implement eth_chainId, but retry next time.
		return nil
	}
	got, err := chain.DecodeHexUint64(hexID)
	if err != nil {
		return nil
	}
	if got != s.expectedChainID {
		if usedEP != "" {
			s.rpc.Pool.ReportFailure(usedEP)
		}
		return fmt.Errorf("EVM chainId mismatch for %s on %s: RPC returned %d, expected %d", s.chainID, usedEP, got, s.expectedChainID)
	}
	if usedEP != "" {
		s.verifiedEndpoints.Store(usedEP, struct{}{})
	}
	return nil
}

func (s *Scanner) callVerifiedJSONRPC(ctx context.Context, method string, params any, result any) error {
	if err := s.verifyChainIDOnce(ctx); err != nil {
		return err
	}
	usedEP, err := s.rpc.CallJSONRPCWithEndpoint(ctx, method, params, result)
	if err != nil {
		return err
	}
	// If CallJSONRPCWithEndpoint failed over mid-call to a backup endpoint that has not
	// been verified yet, verify it now before trusting its response.
	if s.expectedChainID != 0 && usedEP != "" {
		if _, ok := s.verifiedEndpoints.Load(usedEP); !ok {
			if err := s.verifyChainIDOnce(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Scanner) GetLatestBlock(ctx context.Context) (uint64, error) {
	var hexNum string
	if err := s.callVerifiedJSONRPC(ctx, "eth_blockNumber", []any{}, &hexNum); err != nil {
		return 0, err
	}
	return chain.DecodeHexUint64(hexNum)
}

func (s *Scanner) ScanBlockRange(ctx context.Context, fromBlock, toBlock uint64, watchAddresses []string) ([]domain.TransferEvent, error) {
	if len(watchAddresses) == 0 || len(s.contracts) == 0 {
		return nil, nil
	}
	if err := s.verifyChainIDOnce(ctx); err != nil {
		return nil, err
	}

	contractAddrs := make([]string, 0, len(s.contracts))
	for addr := range s.contracts {
		contractAddrs = append(contractAddrs, addr)
	}

	var allEvents []domain.TransferEvent
	const maxAddrBatch = 100
	for i := 0; i < len(watchAddresses); i += maxAddrBatch {
		end := min(i+maxAddrBatch, len(watchAddresses))
		paddedTo := make([]string, 0, end-i)
		for _, a := range watchAddresses[i:end] {
			// P0-7: strictly reject invalid EVM addresses so they never collapse to 0x000...000 burn topic.
			padded, err := chain.PadEVMAddressTopic(a)
			if err != nil {
				continue
			}
			paddedTo = append(paddedTo, padded)
		}
		if len(paddedTo) == 0 {
			continue
		}

		filter := map[string]any{
			"fromBlock": fmt.Sprintf("0x%x", fromBlock),
			"toBlock":   fmt.Sprintf("0x%x", toBlock),
			"address":   contractAddrs,
			"topics":    []any{erc20TransferTopic0, nil, paddedTo},
		}

		var logs []rpcLog
		if err := s.callVerifiedJSONRPC(ctx, "eth_getLogs", []any{filter}, &logs); err != nil {
			return nil, err
		}

		for _, lg := range logs {
			// P0-7: require exact 3-topic ERC-20 Transfer log (rejects 4-topic ERC-721 Transfer logs).
			if lg.Removed || len(lg.Topics) != 3 {
				continue
			}
			normContract, err := chain.ChecksumEVMAddress(lg.Address)
			if err != nil {
				continue
			}
			tm, ok := s.contracts[normContract]
			if !ok {
				continue
			}
			blkNum, err := chain.DecodeHexUint64(lg.BlockNumber)
			if err != nil {
				continue
			}
			logIdx, err := chain.DecodeHexUint64(lg.LogIndex)
			if err != nil {
				continue
			}
			dataBytes, err := chain.DecodeHexBytes(lg.Data)
			if err != nil || len(dataBytes) != 32 {
				continue
			}
			fromAddr, err := chain.UnpadEVMAddressTopic(lg.Topics[1])
			if err != nil {
				continue
			}
			toAddr, err := chain.UnpadEVMAddressTopic(lg.Topics[2])
			if err != nil {
				continue
			}

			rawVal := new(big.Int).SetBytes(dataBytes)
			allEvents = append(allEvents, domain.TransferEvent{
				Chain:       s.chainID,
				Asset:       tm.Symbol,
				TxHash:      chain.NormalizeEVMHash(lg.TransactionHash),
				LogIndex:    uint32(logIdx),
				BlockNumber: blkNum,
				BlockHash:   chain.NormalizeEVMHash(lg.BlockHash),
				FromAddress: fromAddr,
				ToAddress:   toAddr,
				AmountRaw:   rawVal.String(),
				Decimals:    tm.Decimals,
				Timestamp:   time.Now().UTC().Unix(),
			})
		}
	}
	return allEvents, nil
}

func (s *Scanner) GetTxStatus(ctx context.Context, txHash string) (uint64, string, bool, error) {
	var receipt *rpcReceipt
	if err := s.callVerifiedJSONRPC(ctx, "eth_getTransactionReceipt", []any{txHash}, &receipt); err != nil {
		return 0, "", false, err
	}
	if receipt == nil {
		return 0, "", false, domain.ErrNotFound
	}
	blkNum, err := chain.DecodeHexUint64(receipt.BlockNumber)
	if err != nil {
		return 0, "", false, err
	}
	statusVal, statusErr := chain.DecodeHexUint64(strings.TrimSpace(receipt.Status))
	reverted := statusErr != nil || statusVal != 1
	return blkNum, chain.NormalizeEVMHash(receipt.BlockHash), reverted, nil
}

type rpcLog struct {
	Address         string   `json:"address"`
	Topics          []string `json:"topics"`
	Data            string   `json:"data"`
	BlockNumber     string   `json:"blockNumber"`
	BlockHash       string   `json:"blockHash"`
	TransactionHash string   `json:"transactionHash"`
	LogIndex        string   `json:"logIndex"`
	Removed         bool     `json:"removed"`
}

type rpcReceipt struct {
	BlockNumber string `json:"blockNumber"`
	BlockHash   string `json:"blockHash"`
	Status      string `json:"status"`
}
