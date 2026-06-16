package middleware

import (
	"crypto/subtle"
	"net/http"
)

// contextKey is an unexported type for context keys to avoid collisions.
type contextKey string

const (
	// AuthenticatedKey is the context key storing the authenticated state.
	AuthenticatedKey contextKey = "authenticated"
)

// Authenticate returns middleware that validates the X-DAEMONBOX-TOKEN header
// against the configured shared secret using constant-time comparison.
func Authenticate(token string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			provided := r.Header.Get("X-DAEMONBOX-TOKEN")
			if provided == "" {
				http.Error(w, `{"error":"missing authentication token"}`, http.StatusUnauthorized)
				return
			}
			// Constant-time comparison to prevent timing attacks.
			if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
				http.Error(w, `{"error":"invalid authentication token"}`, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
