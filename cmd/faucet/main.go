package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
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

//go:embed favicon.svg
var faucetFaviconSVG []byte

const (
	// Anvil default unlocked account #0 (funded with 10,000 ETH + 1,000,000 Mock USDC/USDT)
	defaultSender = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"

	// Mainnet contract addresses injected into Anvil by sandbox/init-anvil.sh
	baseUSDCAddr = "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913"
	bscUSDTAddr  = "0x55d398326f99059ff775485246999027b3197955"
	bscUSDCAddr  = "0x8ac76a51cc950d9822d68b83fe1ad97b32cd580d"

	// ERC-20 transfer(address,uint256) selector
	transferSelector = "a9059cbb"
)

type rpcClient struct {
	endpoint string
	http     *http.Client

	opMu           sync.Mutex // serializes mutating Anvil RPC sequences (snapshot/tx/mine/revert)
	mu             sync.Mutex
	lastSnapshotID string
	lastSnapshotAt time.Time
	lastTxHash     string
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *rpcClient) call(method string, params ...any) (json.RawMessage, error) {
	if params == nil {
		params = []any{}
	}
	body, _ := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  method,
		Params:  params,
	})
	resp, err := c.http.Post(c.endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("rpc %s request failed: %w", method, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	var out rpcResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("rpc %s decode failed: %w", method, err)
	}
	if out.Error != nil {
		return nil, fmt.Errorf("rpc %s error (%d): %s", method, out.Error.Code, out.Error.Message)
	}
	return out.Result, nil
}

func (c *rpcClient) blockNumber() (uint64, error) {
	res, err := c.call("eth_blockNumber")
	if err != nil {
		return 0, err
	}
	var hexStr string
	if err := json.Unmarshal(res, &hexStr); err != nil {
		return 0, err
	}
	return parseHexUint(hexStr), nil
}

func (c *rpcClient) hasContractCode(addr string) (bool, error) {
	res, err := c.call("eth_getCode", addr, "latest")
	if err != nil {
		return false, err
	}
	var code string
	if err := json.Unmarshal(res, &code); err != nil {
		return false, err
	}
	trimmed := strings.TrimSpace(strings.ToLower(code))
	return trimmed != "" && trimmed != "0x", nil
}

func (c *rpcClient) chainID() (uint64, error) {
	res, err := c.call("eth_chainId")
	if err != nil {
		return 0, err
	}
	var hexStr string
	if err := json.Unmarshal(res, &hexStr); err != nil {
		return 0, err
	}
	return parseHexUint(hexStr), nil
}

func main() {
	addr := os.Getenv("FAUCET_ADDR")
	if addr == "" {
		addr = ":8546"
	}
	anvilRPC := os.Getenv("ANVIL_RPC_URL")
	if anvilRPC == "" {
		anvilRPC = "http://anvil:8545"
	}

	client := &rpcClient{
		endpoint: anvilRPC,
		http:     &http.Client{Timeout: 10 * time.Second},
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/favicon.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		_, _ = w.Write(faucetFaviconSVG)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(faucetHTML))
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		blk, err := client.blockNumber()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		cid, _ := client.chainID()
		contractsReady, _ := client.hasContractCode(baseUSDCAddr)
		client.mu.Lock()
		snap := client.lastSnapshotID
		snapValid := snap != "" && time.Since(client.lastSnapshotAt) <= 10*time.Minute
		tx := client.lastTxHash
		client.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"block_number":     blk,
			"chain_id":         cid,
			"contracts_ready":  contractsReady,
			"has_reorg_target": snapValid,
			"last_tx_hash":     tx,
		})
	})

	mux.HandleFunc("/api/transfer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
			return
		}
		var req struct {
			Token    string `json:"token"`
			To       string `json:"to"`
			Amount   string `json:"amount"`
			Snapshot *bool  `json:"snapshot"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}

		trimmedTo := strings.TrimSpace(req.To)
		toAddr, err := chain.ChecksumEVMAddress(trimmedTo)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid EVM address (must be 0x... 42 chars)"})
			return
		}
		amt, err := decimal.NewFromString(strings.TrimSpace(req.Amount))
		if err != nil || amt.LessThanOrEqual(decimal.Zero) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid positive amount"})
			return
		}

		var (
			contract string
			decimals int32
		)
		switch strings.ToLower(strings.TrimSpace(req.Token)) {
		case "bsc_usdt":
			contract, decimals = bscUSDTAddr, 18
		case "bsc_usdc":
			contract, decimals = bscUSDCAddr, 18
		default:
			contract, decimals = baseUSDCAddr, 6
		}

		client.opMu.Lock()
		defer client.opMu.Unlock()

		// Guard against Anvil restarting without anvil-init (empty address would silently accept a 21k-gas tx with 0 Transfer logs).
		hasCode, codeErr := client.hasContractCode(contract)
		if codeErr != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": codeErr.Error()})
			return
		}
		if !hasCode {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "sandbox MockERC20 contract missing on Anvil (node restarted without init); please reset sandbox"})
			return
		}

		// Take an evm_snapshot right before broadcasting only when requested (defaults to true for standalone faucet UI).
		takeSnapshot := req.Snapshot == nil || *req.Snapshot
		var snapID string
		if takeSnapshot {
			if snapRes, err := client.call("evm_snapshot"); err == nil {
				_ = json.Unmarshal(snapRes, &snapID)
			}
		}

		rawInt := amt.Shift(decimals).BigInt()
		paddedTopic, _ := chain.PadEVMAddressTopic(toAddr)
		toPadded := strings.TrimPrefix(paddedTopic, "0x")
		callData := fmt.Sprintf("0x%s%s%064x", transferSelector, toPadded, rawInt)

		txRes, err := client.call("eth_sendTransaction", map[string]string{
			"from": defaultSender,
			"to":   contract,
			"data": callData,
		})
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		var txHash string
		_ = json.Unmarshal(txRes, &txHash)

		// Mine 1 block immediately so the transaction is included without waiting.
		_, _ = client.call("anvil_mine", "0x1")
		blk, _ := client.blockNumber()

		client.mu.Lock()
		if takeSnapshot && snapID != "" {
			client.lastSnapshotID = snapID
			client.lastSnapshotAt = time.Now()
		} else {
			client.lastSnapshotID = ""
			client.lastSnapshotAt = time.Time{}
		}
		client.lastTxHash = txHash
		client.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"tx_hash":      txHash,
			"block_number": blk,
			"contract":     contract,
		})
	})

	mux.HandleFunc("/api/mine", func(w http.ResponseWriter, r *http.Request) {
		client.opMu.Lock()
		defer client.opMu.Unlock()

		n, _ := strconv.Atoi(r.URL.Query().Get("blocks"))
		if n <= 0 {
			n = 20
		}
		if _, err := client.call("anvil_mine", fmt.Sprintf("0x%x", n)); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		blk, _ := client.blockNumber()
		client.mu.Lock()
		client.lastSnapshotID = ""
		client.lastSnapshotAt = time.Time{}
		client.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"block_number": blk, "mined": n})
	})

	mux.HandleFunc("/api/reorg", func(w http.ResponseWriter, r *http.Request) {
		client.opMu.Lock()
		defer client.opMu.Unlock()

		client.mu.Lock()
		snapID := client.lastSnapshotID
		snapAt := client.lastSnapshotAt
		lastTx := client.lastTxHash
		if snapID != "" && time.Since(snapAt) > 10*time.Minute {
			client.lastSnapshotID = ""
			client.lastSnapshotAt = time.Time{}
			snapID = ""
		}
		client.mu.Unlock()

		if snapID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no recent 1-block transfer snapshot available to reorg (send a 1-block confirming transfer first)"})
			return
		}
		preReorgBlk, _ := client.blockNumber()
		if _, err := client.call("evm_revert", snapID); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		revertedBlk, _ := client.blockNumber()
		// Mine enough empty blocks on the canonical fork to strictly surpass pre-reorg height (longest-chain rule).
		mineBlocks := uint64(2)
		if preReorgBlk >= revertedBlk {
			if needed := preReorgBlk - revertedBlk + 1; needed > mineBlocks {
				mineBlocks = needed
			}
		}
		if mineBlocks > 50 {
			mineBlocks = 50
		}
		_, _ = client.call("anvil_mine", fmt.Sprintf("0x%x", mineBlocks))
		blk, _ := client.blockNumber()

		client.mu.Lock()
		client.lastSnapshotID = ""
		client.lastSnapshotAt = time.Time{}
		client.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"reverted_tx":  lastTx,
			"block_number": blk,
		})
	})

	slog.Info("Foundry Anvil Web Faucet listening", "addr", addr, "anvil_rpc", anvilRPC)
	if err := http.ListenAndServe(addr, mux); err != nil {
		slog.Error("faucet server exited", "err", err)
		os.Exit(1)
	}
}

func parseHexUint(h string) uint64 {
	s := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), "0x")
	if s == "" {
		return 0
	}
	n, _ := new(big.Int).SetString(s, 16)
	if n == nil {
		return 0
	}
	return n.Uint64()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

const faucetHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<title>OpenPayGate — Foundry Anvil Sandbox Faucet</title>
<link rel="icon" type="image/svg+xml" href="/favicon.svg"/>
<style>
  body { font-family: system-ui, -apple-system, sans-serif; background: #0b1020; color: #e8eefc; max-width: 620px; margin: 36px auto; padding: 0 16px; line-height: 1.5; }
  .card { background: #121a30; border: 1px solid #223055; border-radius: 14px; padding: 20px; margin-bottom: 16px; }
  h2, h3 { margin-top: 0; }
  label { font-size: 13px; color: #9fb0d6; }
  input, select { width: 100%; box-sizing: border-box; background: #0f172a; color: #e8eefc; border: 1px solid #223055; border-radius: 8px; padding: 10px; margin: 6px 0 12px; }
  button { background: #38bdf8; color: #081221; border: none; border-radius: 8px; padding: 10px 16px; font-weight: 600; cursor: pointer; margin-right: 8px; }
  button:hover { opacity: 0.9; }
  button.warn { background: #f59e0b; }
  .mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; word-break: break-all; font-size: 12.5px; color: #86efac; }
  .kv { font-size: 13px; color: #cbd5e1; margin: 4px 0; }
  .kv code { background: #0f172a; padding: 2px 6px; border-radius: 4px; color: #7dd3fc; font-size: 12px; }
</style>
</head>
<body>
  <div class="card">
    <h2 style="display:flex;align-items:center;gap:10px"><img src="/favicon.svg" alt="OpenPayGate" width="26" height="26"/>Foundry Anvil Local EVM Sandbox</h2>
    <div id="status" style="color:#93a4cc;font-size:13px;margin-bottom:12px">Connecting to Anvil RPC...</div>
    <button onclick="mine(20)">Mine 20 Blocks (Instant Confirmations)</button>
    <button class="warn" onclick="reorg()">Trigger Real Reorg (evm_revert)</button>
  </div>

  <div class="card">
    <h3>Send Real ERC-20 Transfer via Anvil</h3>
    <label>Network &amp; Token (Injected at Real Mainnet Contract Addresses)</label>
    <select id="token">
      <option value="base_usdc">Base — USDC (6 decimals · 0x8335...2913)</option>
      <option value="bsc_usdt">BSC — USDT (18 decimals · 0x55d3...7955)</option>
      <option value="bsc_usdc">BSC — USDC (18 decimals · 0x8ac7...580d)</option>
    </select>
    <label>Recipient Address (Copy from OpenPayGate Checkout)</label>
    <input id="to" placeholder="0x1111111111111111111111111111111111111111"/>
    <label>Exact Decimal Amount (Copy exact fingerprinted amount, e.g. 19.9037)</label>
    <input id="amount" placeholder="19.9037"/>
    <button onclick="sendTx()">Broadcast ERC-20 Transfer</button>
    <div id="res" class="mono" style="margin-top:12px"></div>
  </div>

  <div class="card">
    <h3>Connect MetaMask / OKX Wallet Directly</h3>
    <div class="kv">RPC URL: <code>http://localhost:8545</code></div>
    <div class="kv">Chain ID: <code>8453</code> (Base)</div>
    <div class="kv">Test Private Key (10,000 ETH + 1M USDC/USDT):<br/><code>0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80</code></div>
    <div class="kv">Base USDC Token Address: <code>0x833589fcd6edb6e08f4c7c32d4f71b54bda02913</code></div>
  </div>

<script>
async function refresh() {
  try {
    const r = await fetch('/api/status').then(x => x.json());
    if (r.error) {
      document.getElementById('status').innerText = 'Anvil error: ' + r.error;
      return;
    }
    document.getElementById('status').innerText =
      'Anvil Block #' + r.block_number + ' | Chain ID: ' + r.chain_id + ' (auto-mining every 2s)';
  } catch (e) {
    document.getElementById('status').innerText = 'Waiting for Anvil...';
  }
}
setInterval(refresh, 2000); refresh();

async function sendTx() {
  const r = await fetch('/api/transfer', {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({ token: token.value, to: to.value, amount: amount.value })
  }).then(x => x.json());
  res.innerText = r.error
    ? ('Error: ' + r.error)
    : ('Mined in block #' + r.block_number + '\ntx_hash: ' + r.tx_hash);
  refresh();
}
async function mine(n) {
  const r = await fetch('/api/mine?blocks=' + n, { method: 'POST' }).then(x => x.json());
  res.innerText = r.error ? ('Error: ' + r.error) : ('Mined ' + n + ' blocks -> current block #' + r.block_number);
  refresh();
}
async function reorg() {
  const r = await fetch('/api/reorg', { method: 'POST' }).then(x => x.json());
  res.innerText = r.error ? ('Error: ' + r.error) : ('Reorg executed! Reverted tx: ' + r.reverted_tx + ' -> new block #' + r.block_number);
  refresh();
}
</script>
</body>
</html>`
