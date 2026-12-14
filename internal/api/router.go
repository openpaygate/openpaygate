package api

import (
	"context"
	"crypto/subtle"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/openpaygate/openpaygate/internal/api/admin"
	"github.com/openpaygate/openpaygate/pkg/api/easypay"
	"github.com/openpaygate/openpaygate/pkg/api/httputil"
	apimw "github.com/openpaygate/openpaygate/pkg/api/middleware"
	v1 "github.com/openpaygate/openpaygate/pkg/api/v1"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/metrics"
)

// RateLimitByIP re-exports pkg/api/middleware.RateLimitByIP for internal CE callers.
var RateLimitByIP = apimw.RateLimitByIP

type ctxKey string

const rawRemoteAddrKey ctxKey = "raw_remote_addr"

type DemoRouter interface {
	Routes() chi.Router
}

type RouterDeps struct {
	Store            domain.Store
	V1Handler        *v1.Handler
	EasyPay          *easypay.Handler
	Admin            *admin.Handler
	Demo             DemoRouter
	DemoMode         bool
	DemoRateLimitRPM int
	FrontendFS       fs.FS // optional embedded Vite SPA dist/
	TrustedProxy     bool
	MetricsToken     string
}

func NewRouter(deps RouterDeps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	// Preserve original peer RemoteAddr before any proxy header rewriting (used by /metrics loopback check).
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), rawRemoteAddrKey, r.RemoteAddr)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	if deps.TrustedProxy {
		r.Use(apimw.SafeTrustedProxyRealIP)
	}
	r.Use(middleware.Recoverer)
	r.Use(httputil.SecurityHeadersMiddleware)

	r.Get("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
	})

	healthHandler := func(w http.ResponseWriter, r *http.Request) {
		if err := deps.Store.Ping(r.Context()); err != nil {
			httputil.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unhealthy"})
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
	r.Get("/healthz", healthHandler)
	r.Get("/readyz", healthHandler)
	r.Get("/livez", func(w http.ResponseWriter, _ *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.With(metricsAuthMiddleware(deps.Store, deps.MetricsToken)).Get("/metrics", metrics.Default.Handler())

	if deps.V1Handler != nil {
		r.Group(func(r chi.Router) {
			r.Use(apimw.RateLimitByIP(120))
			r.Mount("/v1", deps.V1Handler.Routes())
		})
	}
	if deps.EasyPay != nil {
		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(60 * time.Second))
			r.Use(apimw.RateLimitByIP(120))
			r.Mount("/easypay", deps.EasyPay.Routes())
		})
	}
	if deps.Admin != nil {
		loginLimiter := apimw.RateLimitByIP(15)
		demoBindLimiter := apimw.RateLimitByIP(deps.DemoRateLimitRPM)
		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(60 * time.Second))
			r.Use(apimw.RateLimitByIP(120))
			if deps.DemoMode {
				r.Use(DemoReadOnlyMiddleware(demoBindLimiter))
			}
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					clean := path.Clean(r.URL.Path)
					if clean == "/admin/api/login" || clean == "/admin/api/setup" {
						loginLimiter(next).ServeHTTP(w, r)
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			r.Mount("/admin/api", deps.Admin.Routes())
		})
	}

	if deps.DemoMode && deps.Demo != nil {
		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(60 * time.Second))
			r.Use(apimw.RateLimitByIP(120))
			r.Mount("/api/demo", deps.Demo.Routes())
		})
	} else {
		r.Get("/api/demo/runtime", func(w http.ResponseWriter, _ *http.Request) {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"demo_mode": false})
		})
	}

	if deps.FrontendFS != nil {
		r.NotFound(spaHandler(deps.FrontendFS))
	}

	return r
}

func spaHandler(staticFS fs.FS) http.HandlerFunc {
	fileServer := http.FileServer(http.FS(staticFS))
	return func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}
		if f, err := staticFS.Open(cleanPath); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/"
		fileServer.ServeHTTP(w, r2)
	}
}

// DemoReadOnlyMiddleware enforces strict read-only isolation on /admin/api/* when DEMO_MODE=true,
// while permitting logout and rate-limited orphan 1-click bind (/admin/api/transactions/{id}/bind).
func DemoReadOnlyMiddleware(bindRateLimiter func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			clean := path.Clean(r.URL.Path)
			if r.Method == http.MethodPost && clean == "/admin/api/logout" {
				next.ServeHTTP(w, r)
				return
			}
			if r.Method == http.MethodPost && strings.HasPrefix(clean, "/admin/api/transactions/") && strings.HasSuffix(clean, "/bind") {
				if bindRateLimiter != nil {
					bindRateLimiter(next).ServeHTTP(w, r)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			httputil.WriteJSON(w, http.StatusForbidden, map[string]string{
				"code":    "DEMO_READ_ONLY",
				"error":   "Read-only in Live Demo. Deploy your own instance in 3 minutes with Docker.",
				"message": "Read-only in Live Demo. Deploy your own instance in 3 minutes with Docker.",
			})
		})
	}
}

func metricsAuthMiddleware(store domain.Store, token string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if token != "" {
				auth := r.Header.Get("Authorization")
				const prefix = "Bearer "
				if strings.HasPrefix(auth, prefix) && subtle.ConstantTimeCompare([]byte(auth[len(prefix):]), []byte(token)) == 1 {
					next.ServeHTTP(w, r)
					return
				}
				httputil.WriteErr(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			// Always verify the raw TCP peer RemoteAddr (immune to spoofed X-Real-IP / X-Forwarded-For).
			rawPeer, _ := r.Context().Value(rawRemoteAddrKey).(string)
			if rawPeer == "" {
				rawPeer = r.RemoteAddr
			}
			if ip := net.ParseIP(apimw.ExtractHostIP(rawPeer)); ip != nil && ip.IsLoopback() {
				next.ServeHTTP(w, r)
				return
			}
			if store != nil {
				if cookie, err := r.Cookie(admin.SessionCookieName); err == nil && cookie.Value != "" {
					if sess, err := store.GetAdminSession(r.Context(), cookie.Value); err == nil && time.Now().UTC().Before(sess.ExpiresAt) {
						next.ServeHTTP(w, r)
						return
					}
				}
			}
			httputil.WriteErr(w, http.StatusUnauthorized, "metrics restricted to localhost or admin session")
		})
	}
}
