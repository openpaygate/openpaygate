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
	return NewSafeTrustedProxyRealIP(nil)(next)
}

// NewSafeTrustedProxyRealIP returns middleware that trusts forwarded headers only when the direct peer
// matches one of the configured trustedCIDRs (or private/loopback/link-local when trustedCIDRs is empty),
// joining all X-Forwarded-For header values and walking right-to-left past trusted proxy hops.
func NewSafeTrustedProxyRealIP(trustedCIDRs []string) func(http.Handler) http.Handler {
	var prefixes []netip.Prefix
	for _, raw := range trustedCIDRs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if p, err := netip.ParsePrefix(raw); err == nil {
			prefixes = append(prefixes, p)
			continue
		}
		if a, err := netip.ParseAddr(raw); err == nil {
			a = a.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	isTrusted := func(ip netip.Addr) bool {
		ip = ip.Unmap()
		if len(prefixes) == 0 {
			return isTrustedProxyIP(ip)
		}
		for _, p := range prefixes {
			if p.Contains(ip) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peerIP, err := netip.ParseAddr(ExtractHostIP(r.RemoteAddr))
			if err == nil && isTrusted(peerIP) {
				if clientIP := extractRightmostClientIP(r, isTrusted); clientIP != "" {
					r.RemoteAddr = clientIP
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isTrustedProxyIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func extractRightmostClientIP(r *http.Request, isTrusted func(netip.Addr) bool) string {
	// Prefer Cloudflare's single-value authoritative edge header when arriving via a trusted proxy (e.g. cloudflared).
	if cfVals := r.Header.Values("CF-Connecting-IP"); len(cfVals) == 1 {
		if cfIP := strings.TrimSpace(cfVals[0]); cfIP != "" {
			if addr, err := netip.ParseAddr(cfIP); err == nil {
				return addr.Unmap().String()
			}
		}
	}
	if vals := r.Header.Values("X-Forwarded-For"); len(vals) > 0 {
		xff := strings.Join(vals, ",")
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(parts[i])
			if addr, err := netip.ParseAddr(cand); err == nil {
				if !isTrusted(addr) || i == 0 {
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
