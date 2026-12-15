package handlers

import (
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

// RequireSession rejects requests without a valid session JWT. The token is read
// from the Authorization header (Bearer), the session_token cookie or the token
// query parameter used by server-to-server callers.
func RequireSession(jwtSecret string) gin.HandlerFunc {
	return auth.GinSession(jwtSecret, auth.GinConfig{AllowQuery: true})
}
