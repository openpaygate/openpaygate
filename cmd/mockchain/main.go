package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/shopspring/decimal"
)

const (
	transferTopic0 = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"
	baseUSDCAddr   = "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913"
	bscUSDTAddr    = "0x55d398326f99059ff775485246999027b3197955"
)

type evmLog struct {
	Address         string   `json:"address"`
	Topics          []string `json:"topics"`
	Data            string   `json:"data"`
	BlockNumber     string   `json:"blockNumber"`
	BlockHash       string   `json:"blockHash"`
	TransactionHash string   `json:"transactionHash"`
	LogIndex        string   `json:"logIndex"`
	Removed         bool     `json:"removed"`
}

type evmReceipt struct {
	TransactionHash string `json:"transactionHash"`
	BlockNumber     string `json:"blockNumber"`
	BlockHash       string `json:"blockHash"`
	Status          string `json:"status"`
}

type chainState struct {
	mu          sync.RWMutex
	blockNumber uint64
	logs        []evmLog
	receipts    map[string]*evmReceipt
}

func newChainState() *chainState {
	return &chainState{
		blockNumber: 1000,
		receipts:    make(map[string]*evmReceipt),
	}
}

func (c *chainState) mine(n uint64) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.blockNumber += n
	return c.blockNumber
}

func (c *chainState) emitTransfer(chainID, toAddr, amountStr string) (string, uint64, error) {
	trimmedTo := strings.TrimSpace(toAddr)
	normTo, err := chain.ChecksumEVMAddress(trimmedTo)
	if err != nil {
		return "", 0, fmt.Errorf("invalid EVM address (must be 0x... 42 chars)")
	}
	toAddr = normTo
	amt, err := decimal.NewFromString(strings.TrimSpace(amountStr))
	if err != nil || amt.LessThanOrEqual(decimal.Zero) {
		return "", 0, fmt.Errorf("invalid positive amount")
	}

	contract := baseUSDCAddr
	decimals := int32(6)
	if strings.ToLower(chainID) == "bsc" {
		contract = bscUSDTAddr
		decimals = 18
	}

	rawInt := amt.Shift(decimals).BigInt()
	dataHex := fmt.Sprintf("0x%064x", rawInt)

	c.mu.Lock()
	defer c.mu.Unlock()
	c.blockNumber++
	blk := c.blockNumber
	blkHex := fmt.Sprintf("0x%x", blk)
	blkHash := "0x" + randHex(32)
	txHash := "0x" + randHex(32)
	fromTopic := padTopic("0x9999999999999999999999999999999999999999")
	toTopic := padTopic(toAddr)

	c.logs = append(c.logs, evmLog{
		Address:         contract,
		Topics:          []string{transferTopic0, fromTopic, toTopic},
		Data:            dataHex,
		BlockNumber:     blkHex,
		BlockHash:       blkHash,
		TransactionHash: txHash,
		LogIndex:        "0x0",
		Removed:         false,
	})
	c.receipts[txHash] = &evmReceipt{
		TransactionHash: txHash,
		BlockNumber:     blkHex,
		BlockHash:       blkHash,
		Status:          "0x1",
	}
	return txHash, blk, nil
}

func (c *chainState) reorgTx(txHash string) bool {
	txHash = strings.ToLower(strings.TrimSpace(txHash))
	c.mu.Lock()
	defer c.mu.Unlock()
	rec, ok := c.receipts[txHash]
	if !ok {
		return false
	}
	rec.Status = "0x0"
	delete(c.receipts, txHash)
	for i := range c.logs {
		if c.logs[i].TransactionHash == txHash {
			c.logs[i].Removed = true
		}
	}
	return true
}

func main() {
	addr := os.Getenv("MOCKCHAIN_ADDR")
	if addr == "" {
		addr = ":8545"
	}
	state := newChainState()

	// Auto-mine 1 block every 2 seconds
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			state.mine(1)
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			handleRPC(w, r, state)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(faucetHTML))
	})

	mux.HandleFunc("/faucet/status", func(w http.ResponseWriter, _ *http.Request) {
		state.mu.RLock()
		blk := state.blockNumber
		txCount := len(state.logs)
		state.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"block_number": blk, "tx_count": txCount})
	})

	mux.HandleFunc("/faucet/transfer", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Chain  string `json:"chain"`
			To     string `json:"to"`
			Amount string `json:"amount"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		txHash, blk, err := state.emitTransfer(req.Chain, req.To, req.Amount)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		slog.Info("faucet transfer mined", "chain", req.Chain, "to", req.To, "amount", req.Amount, "tx_hash", txHash, "block", blk)
		writeJSON(w, http.StatusOK, map[string]any{"tx_hash": txHash, "block_number": blk})
	})

	mux.HandleFunc("/faucet/mine", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.ParseUint(r.URL.Query().Get("blocks"), 10, 64)
		if n == 0 || n > 500 {
			n = 20
		}
		blk := state.mine(n)
		writeJSON(w, http.StatusOK, map[string]any{"block_number": blk})
	})

	mux.HandleFunc("/faucet/reorg", func(w http.ResponseWriter, r *http.Request) {
		txHash := r.URL.Query().Get("tx_hash")
		ok := state.reorgTx(txHash)
		writeJSON(w, http.StatusOK, map[string]any{"reorged": ok, "tx_hash": txHash})
	})

	slog.Info("local EVM mockchain started", "addr", addr, "faucet_ui", "http://localhost:8545")
	if err := http.ListenAndServe(addr, mux); err != nil {
		panic(err)
	}
}

func handleRPC(w http.ResponseWriter, r *http.Request, c *chainState) {
	var req struct {
		JSONRPC string            `json:"jsonrpc"`
		ID      any               `json:"id"`
		Method  string            `json:"method"`
		Params  []json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
		return
	}

	var result any
	switch req.Method {
	case "eth_chainId":
		result = "0x2105" // Base mainnet chain ID for local simulation
	case "eth_blockNumber":
		c.mu.RLock()
		result = fmt.Sprintf("0x%x", c.blockNumber)
		c.mu.RUnlock()
	case "eth_getLogs":
		result = filterLogs(c, req.Params)
	case "eth_getTransactionReceipt":
		if len(req.Params) > 0 {
			var txHash string
			_ = json.Unmarshal(req.Params[0], &txHash)
			c.mu.RLock()
			result = c.receipts[strings.ToLower(txHash)]
			c.mu.RUnlock()
		}
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"error":   map[string]any{"code": -32601, "message": "method not found: " + req.Method},
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"jsonrpc": "2.0",
		"id":      req.ID,
		"result":  result,
	})
}

func filterLogs(c *chainState, params []json.RawMessage) []evmLog {
	if len(params) == 0 {
		return []evmLog{}
	}
	var f struct {
		FromBlock string   `json:"fromBlock"`
		ToBlock   string   `json:"toBlock"`
		Address   any      `json:"address"`
		Topics    []any    `json:"topics"`
	}
	_ = json.Unmarshal(params[0], &f)

	fromBlk := parseHexUint(f.FromBlock)
	toBlk := parseHexUint(f.ToBlock)
	if toBlk == 0 {
		toBlk = ^uint64(0)
	}

	addrSet := map[string]struct{}{}
	switch v := f.Address.(type) {
	case string:
		addrSet[strings.ToLower(strings.TrimSpace(v))] = struct{}{}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				addrSet[strings.ToLower(strings.TrimSpace(s))] = struct{}{}
			}
		}
	}

	toTopicSet := map[string]struct{}{}
	if len(f.Topics) >= 3 && f.Topics[2] != nil {
		switch v := f.Topics[2].(type) {
		case string:
			toTopicSet[chain.NormalizeEVMHash(v)] = struct{}{}
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok {
					toTopicSet[chain.NormalizeEVMHash(s)] = struct{}{}
				}
			}
		}
	}

	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]evmLog, 0)
	for _, lg := range c.logs {
		if lg.Removed {
			continue
		}
		blk := parseHexUint(lg.BlockNumber)
		if blk < fromBlk || blk > toBlk {
			continue
		}
		if len(addrSet) > 0 {
			if _, ok := addrSet[strings.ToLower(strings.TrimSpace(lg.Address))]; !ok {
				continue
			}
		}
		if len(toTopicSet) > 0 && len(lg.Topics) >= 3 {
			if _, ok := toTopicSet[chain.NormalizeEVMHash(lg.Topics[2])]; !ok {
				continue
			}
		}
		out = append(out, lg)
	}
	return out
}

func parseHexUint(h string) uint64 {
	s := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), "0x")
	if s == "" || s == "latest" {
		return 0
	}
	n, _ := new(big.Int).SetString(s, 16)
	if n == nil {
		return 0
	}
	return n.Uint64()
}

func padTopic(addr string) string {
	p, _ := chain.PadEVMAddressTopic(addr)
	return p
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

const faucetHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8"/>
<title>OpenPayGate 本地测试链水龙头 (Local EVM MockChain)</title>
<style>
  body { font-family: system-ui, sans-serif; background: #0b1020; color: #e8eefc; max-width: 560px; margin: 40px auto; padding: 0 16px; }
  .card { background: #121a30; border: 1px solid #223055; border-radius: 14px; padding: 20px; margin-bottom: 16px; }
  input, select { width: 100%; box-sizing: border-box; background: #0f172a; color: #e8eefc; border: 1px solid #223055; border-radius: 8px; padding: 10px; margin: 6px 0 12px; }
  button { background: #38bdf8; color: #081221; border: none; border-radius: 8px; padding: 10px 16px; font-weight: 600; cursor: pointer; margin-right: 8px; }
  button.warn { background: #f59e0b; }
  .mono { font-family: monospace; word-break: break-all; font-size: 13px; color: #86efac; }
</style>
</head>
<body>
  <div class="card">
    <h2 style="margin-top:0">本地 EVM 测试链控制台 (:8545)</h2>
    <div id="status" style="color:#93a4cc;font-size:13px;margin-bottom:12px">正在读取区块高度...</div>
    <button onclick="mine(20)">立即加速挖 20 个块 (完成确认)</button>
  </div>
  <div class="card">
    <h3 style="margin-top:0">模拟付款人链上转账</h3>
    <label>选择网络 & 稳定币</label>
    <select id="chain">
      <option value="base">Base (USDC - 6位精度)</option>
      <option value="bsc">BSC (USDT - 18位精度)</option>
    </select>
    <label>收款地址 (复制收银台地址 0x...)</label>
    <input id="to" placeholder="0x1111111111111111111111111111111111111111"/>
    <label>转账精准金额 (复制收银台含指纹金额，如 19.9037)</label>
    <input id="amount" placeholder="19.9037"/>
    <button onclick="sendTx()">发送链上转账</button>
    <div id="res" class="mono" style="margin-top:12px"></div>
  </div>
  <div class="card">
    <h3 style="margin-top:0">模拟分叉回滚 (Reorg 测试)</h3>
    <input id="reorgHash" placeholder="粘贴刚才的 tx_hash (0x...)"/>
    <button class="warn" onclick="reorg()">触发 Reorg 回滚</button>
  </div>
<script>
async function refresh() {
  const r = await fetch('/faucet/status').then(x => x.json());
  document.getElementById('status').innerText = '当前区块高度: #' + r.block_number + ' | 累计交易: ' + r.tx_count + ' (每 2 秒自动出块)';
}
setInterval(refresh, 2000); refresh();
async function sendTx() {
  const r = await fetch('/faucet/transfer', {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({ chain: chain.value, to: to.value, amount: amount.value })
  }).then(x => x.json());
  res.innerText = r.error ? ('错误: ' + r.error) : ('已打包进区块 #' + r.block_number + '\ntx_hash: ' + r.tx_hash);
  if (r.tx_hash) reorgHash.value = r.tx_hash;
  refresh();
}
async function mine(n) {
  await fetch('/faucet/mine?blocks=' + n, { method: 'POST' });
  refresh();
}
async function reorg() {
  const r = await fetch('/faucet/reorg?tx_hash=' + encodeURIComponent(reorgHash.value), { method: 'POST' }).then(x => x.json());
  res.innerText = 'Reorg 结果: ' + JSON.stringify(r);
}
</script>
</body>
</html>`
