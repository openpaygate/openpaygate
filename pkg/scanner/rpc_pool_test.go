package scanner

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRPCClient_CallJSONRPC_ExemptsRangeErrorsFromCircuitBreaker(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_RPC", "true")
	for _, code := range []int{35, -32005, -32602} {
		t.Run(fmt.Sprintf("code_%d", code), func(t *testing.T) {
			var primaryHits atomic.Int32
			primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				primaryHits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"error":{"code":%d,"message":"range too large"}}`, code)
			}))
			defer primary.Close()

			backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x1"}`))
			}))
			defer backup.Close()

			client := NewRPCClient([]string{primary.URL, backup.URL}, 2*time.Second, nil)
			var out string
			err := client.CallJSONRPC(context.Background(), "eth_getLogs", []any{}, &out)
			if err == nil {
				t.Fatalf("expected error for JSON-RPC code %d", code)
			}

			picked, err := client.Pool.Pick()
			if err != nil {
				t.Fatalf("Pick() unexpected error: %v", err)
			}
			if picked != primary.URL {
				t.Fatalf("circuit breaker tripped on exempt error code %d: picked %s, want primary %s", code, picked, primary.URL)
			}
			if primaryHits.Load() != 1 {
				t.Fatalf("expected primary to be called once, got %d", primaryHits.Load())
			}
		})
	}
}

func TestRPCClient_CallJSONRPC_TripsCircuitBreakerOnOtherErrors(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_RPC", "true")
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"internal server error"}}`))
	}))
	defer primary.Close()

	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x1"}`))
	}))
	defer backup.Close()

	client := NewRPCClient([]string{primary.URL, backup.URL}, 2*time.Second, nil)
	var out string
	if err := client.CallJSONRPC(context.Background(), "eth_blockNumber", []any{}, &out); err != nil {
		t.Fatalf("expected seamless failover to backup on JSON-RPC code -32000, got err: %v", err)
	}
	if out != "0x1" {
		t.Fatalf("expected backup result 0x1, got %q", out)
	}

	picked, err := client.Pool.Pick()
	if err != nil {
		t.Fatalf("Pick() unexpected error: %v", err)
	}
	if picked != backup.URL {
		t.Fatalf("expected circuit breaker to favor backup %s after non-exempt error, got %s", backup.URL, picked)
	}
}

func TestRPCClient_BlocksPrivateIPAndRedirectsByDefault(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_RPC", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x1"}`))
	}))
	defer srv.Close()

	client := NewRPCClient([]string{srv.URL}, 2*time.Second, nil)
	var out string
	if err := client.CallJSONRPC(context.Background(), "eth_blockNumber", []any{}, &out); err == nil {
		t.Fatalf("expected SSRF-hardened RPCClient to block loopback %s by default", srv.URL)
	}

	// Even when ALLOW_PRIVATE_RPC=true, 3xx redirects MUST NOT be followed (prevents header/API-key exfiltration).
	t.Setenv("ALLOW_PRIVATE_RPC", "true")
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x2"}`))
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	privClient := NewRPCClient([]string{redirector.URL}, 2*time.Second, map[string]string{"TRON-PRO-API-KEY": "secret"})
	if err := privClient.CallJSONRPC(context.Background(), "eth_blockNumber", []any{}, &out); err == nil {
		t.Fatalf("expected 302 redirect from RPC to fail without following")
	}
	if targetHits.Load() != 0 {
		t.Fatalf("RPCClient followed 3xx redirect to %s (%d hits)", target.URL, targetHits.Load())
	}
}
