package auth

import (
	"net/http"
	"strings"

	"github.com/AVZotov/gophermart/internal/logger"
)

// AuthMiddleware returns HTTP middleware that requires a valid
// "Authorization: Bearer <token>" header signed with secret. It responds
// with 401 Unauthorized if the header is missing or the token fails to
// parse; otherwise it injects the token's user ID into the request context
// via WithUserID before calling the next handler.
func AuthMiddleware(secret []byte, l logger.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				h := r.Header.Get("Authorization")
				tokenString, ok := strings.CutPrefix(h, "Bearer ")
				if !ok {
					l.Warn("auth rejected: missing bearer token", "path", r.URL.Path)
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				claims, err := ParseToken(tokenString, secret)
				if err != nil {
					l.Warn("auth rejected: invalid token", "path", r.URL.Path, "err", err)
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				ctx := WithUserID(r.Context(), claims.UserID)
				next.ServeHTTP(w, r.WithContext(ctx))
			},
		)
	}
}
