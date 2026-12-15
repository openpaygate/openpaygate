package mock

import (
	"context"
	"sync"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
)

type txRecord struct {
	blockNumber uint64
	blockHash   string
	reverted    bool
}

// Scanner is an in-memory programmable ChainScanner for deterministic CI E2E & Reorg testing.
type Scanner struct {
	mu          sync.Mutex
	chainID     string
	latestBlock uint64
	events      []domain.TransferEvent
	txs         map[string]txRecord
}

func NewScanner(chainID string, startBlock uint64) *Scanner {
	return &Scanner{
		chainID:     chainID,
		latestBlock: startBlock,
		txs:         make(map[string]txRecord),
	}
}

func (s *Scanner) ChainID() string { return s.chainID }

func (s *Scanner) AdvanceBlocks(n uint64) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latestBlock += n
	return s.latestBlock
}

func (s *Scanner) EmitTransfer(ev domain.TransferEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.BlockNumber == 0 {
		ev.BlockNumber = s.latestBlock
	}
	s.events = append(s.events, ev)
	s.txs[ev.TxHash] = txRecord{
		blockNumber: ev.BlockNumber,
		blockHash:   ev.BlockHash,
		reverted:    false,
	}
}

func (s *Scanner) SimulateReorg(txHash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.txs[txHash]; ok {
		rec.reverted = true
		s.txs[txHash] = rec
	}
}

// SimulateShallowReorg moves a non-reverted tx to a new canonical block number and hash.
func (s *Scanner) SimulateShallowReorg(txHash string, newBlock uint64, newBlockHash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.txs[txHash]; ok {
		rec.blockNumber = newBlock
		rec.blockHash = newBlockHash
		rec.reverted = false
		s.txs[txHash] = rec
	}
}

func (s *Scanner) GetLatestBlock(_ context.Context) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latestBlock, nil
}

func (s *Scanner) ScanBlockRange(_ context.Context, fromBlock, toBlock uint64, watchAddresses []string) ([]domain.TransferEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	watchSet := make(map[string]struct{}, len(watchAddresses))
	for _, a := range watchAddresses {
		if norm, err := chain.NormalizeAddress(s.chainID, a); err == nil {
			a = norm
		}
		watchSet[a] = struct{}{}
	}
	var out []domain.TransferEvent
	for _, ev := range s.events {
		if ev.BlockNumber >= fromBlock && ev.BlockNumber <= toBlock {
			toAddr := ev.ToAddress
			if norm, err := chain.NormalizeAddress(s.chainID, toAddr); err == nil {
				toAddr = norm
			}
			if _, ok := watchSet[toAddr]; ok {
				out = append(out, ev)
			}
		}
	}
	return out, nil
}

func (s *Scanner) GetTxStatus(_ context.Context, txHash string) (uint64, string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.txs[txHash]
	if !ok {
		return 0, "", true, nil
	}
	return rec.blockNumber, rec.blockHash, rec.reverted, nil
}
