package middleware

import (
	"context"
	"log"
	"net/http"
	authentication "project-tap/internal/auth"
	jsonwrite "project-tap/internal/pkg/handler"
	"slices"
	"strings"
)

type contextKey string

const UserClaimsKey contextKey = "user_claims"

// RequireAuth is a middleware that checks for a valid JWT in the Authorization header
// or HttpOnly cookie and ensures the user has one of the allowed roles.
func RequireAuth(allowedRoles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Header first, then cookie
			tokenString, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok {
				if cookie, err := r.Cookie("jwt"); err == nil {
					tokenString = cookie.Value
				}
			}

			claims, err := authentication.ValidateJWT(tokenString)
			if err != nil || claims.Subject != "access" {
				writeAuthError(w, http.StatusUnauthorized, "Unauthorized: missing or invalid access token")
				log.Printf("Unauthorized access attempt: %v", err)
				return
			}

			if len(allowedRoles) > 0 && !slices.Contains(allowedRoles, claims.Role) {
				writeAuthError(w, http.StatusForbidden, "Forbidden: insufficient privileges")
				return
			}

			ctx := context.WithValue(r.Context(), UserClaimsKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	jsonwrite.WriteJSON(w, status, jsonwrite.APIResponse{
		Success: false,
		Message: msg,
	})
}
