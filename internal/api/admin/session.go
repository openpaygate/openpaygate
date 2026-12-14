package admin

import (
	"context"
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

const (
	SessionCookieName = "opg_session"
	CSRFHeaderName    = "X-CSRF-Token"
)

type contextKey string

const sessionContextKey contextKey = "admin_session"

// SessionMiddleware validates the HttpOnly DB-backed session cookie and enforces CSRF tokens on unsafe methods.
func SessionMiddleware(store domain.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(SessionCookieName)
			if err != nil || cookie.Value == "" {
				writeErr(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			sess, err := store.GetAdminSession(r.Context(), cookie.Value)
			if err != nil || time.Now().UTC().After(sess.ExpiresAt) {
				writeErr(w, http.StatusUnauthorized, "session expired")
				return
			}

			if isMutatingMethod(r.Method) {
				csrf := r.Header.Get(CSRFHeaderName)
				if csrf == "" || subtle.ConstantTimeCompare([]byte(csrf), []byte(sess.CSRFToken)) != 1 {
					writeErr(w, http.StatusForbidden, "invalid csrf token")
					return
				}
			}

			ctx := context.WithValue(r.Context(), sessionContextKey, sess)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func SessionFromContext(ctx context.Context) (*domain.AdminSession, bool) {
	sess, ok := ctx.Value(sessionContextKey).(*domain.AdminSession)
	return sess, ok
}

func SetSessionCookie(w http.ResponseWriter, sessionID string, expiresAt time.Time, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sessionID,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}
