package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ExtractHostIP returns the host portion of RemoteAddr without any port suffix.
func ExtractHostIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

// SafeTrustedProxyRealIP only trusts forwarded headers when the direct peer is a private/loopback reverse proxy
// (e.g. Caddy, Nginx, Cloudflare Tunnel), and strips trusted hops from the right of X-Forwarded-For.
func SafeTrustedProxyRealIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peerIP, err := netip.ParseAddr(ExtractHostIP(r.RemoteAddr))
		if err == nil && isTrustedProxyIP(peerIP) {
			if clientIP := extractRightmostClientIP(r); clientIP != "" {
				r.RemoteAddr = clientIP
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isTrustedProxyIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func extractRightmostClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(parts[i])
			if addr, err := netip.ParseAddr(cand); err == nil {
				if !isTrustedProxyIP(addr) || i == 0 {
					return addr.Unmap().String()
				}
			}
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if addr, err := netip.ParseAddr(xri); err == nil {
			return addr.Unmap().String()
		}
	}
	return ""
}
