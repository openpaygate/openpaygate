package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewSafeTrustedProxyRealIP(t *testing.T) {
	run := func(trusted []string, remoteAddr string, headers map[string][]string) string {
		var got string
		h := NewSafeTrustedProxyRealIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = r.RemoteAddr
		}))
		req := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
		req.RemoteAddr = remoteAddr
		for k, vals := range headers {
			for _, v := range vals {
				req.Header.Add(k, v)
			}
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
		return got
	}

	// 1. Direct untrusted public peer CANNOT spoof CF-Connecting-IP or X-Forwarded-For.
	if got := run(nil, "198.51.100.10:12345", map[string][]string{
		"CF-Connecting-IP": {"1.2.3.4"},
		"X-Forwarded-For":  {"5.6.7.8"},
	}); got != "198.51.100.10:12345" {
		t.Fatalf("untrusted peer spoofed RemoteAddr: got %q", got)
	}

	// 2. Trusted Docker/loopback proxy (cloudflared) prefers single valid CF-Connecting-IP.
	if got := run(nil, "172.18.0.3:54321", map[string][]string{
		"CF-Connecting-IP": {"203.0.113.42"},
		"X-Forwarded-For":  {"198.51.100.99, 172.18.0.2"},
	}); got != "203.0.113.42" {
		t.Fatalf("expected CF-Connecting-IP 203.0.113.42, got %q", got)
	}

	// 3. Duplicate/invalid CF-Connecting-IP falls back safely to rightmost untrusted X-Forwarded-For hop.
	if got := run(nil, "172.18.0.3:54321", map[string][]string{
		"CF-Connecting-IP": {"203.0.113.1", "203.0.113.2"},
		"X-Forwarded-For":  {"1.1.1.1", "198.51.100.77, 10.0.0.5"},
	}); got != "198.51.100.77" {
		t.Fatalf("expected fallback to rightmost untrusted XFF 198.51.100.77, got %q", got)
	}

	// 4. Custom TRUSTED_PROXIES CIDR restricts trust strictly to that CIDR.
	if got := run([]string{"10.20.0.0/16"}, "172.18.0.3:54321", map[string][]string{
		"CF-Connecting-IP": {"203.0.113.42"},
	}); got != "172.18.0.3:54321" {
		t.Fatalf("expected non-matching CIDR peer not trusted, got %q", got)
	}
	if got := run([]string{"10.20.0.0/16"}, "10.20.1.9:54321", map[string][]string{
		"X-Real-IP": {"203.0.113.88"},
	}); got != "203.0.113.88" {
		t.Fatalf("expected matching CIDR peer to honor X-Real-IP, got %q", got)
	}

	// 5. With TrustCFConnectingIP=false (non-Cloudflare proxy), spoofed CF-Connecting-IP MUST be ignored in favor of XFF.
	var gotNoCF string
	hNoCF := NewSafeTrustedProxyRealIPWithOptions(RealIPOptions{
		TrustCFConnectingIP: false,
	})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotNoCF = r.RemoteAddr
	}))
	reqNoCF := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	reqNoCF.RemoteAddr = "172.18.0.3:54321"
	reqNoCF.Header.Set("CF-Connecting-IP", "203.0.113.99")
	reqNoCF.Header.Set("X-Forwarded-For", "198.51.100.55")
	hNoCF.ServeHTTP(httptest.NewRecorder(), reqNoCF)
	if gotNoCF != "198.51.100.55" {
		t.Fatalf("expected XFF 198.51.100.55 when TrustCFConnectingIP=false, got %q", gotNoCF)
	}
}
