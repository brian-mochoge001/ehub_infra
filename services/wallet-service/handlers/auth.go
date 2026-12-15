package handlers

import (
	"crypto/subtle"
	"net/http"

	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

// RequireSession rejects requests without a valid session JWT. The token is read
// from the Authorization header (Bearer) or the session_token cookie.
func RequireSession(secret string) gin.HandlerFunc {
	return auth.GinSession(secret)
}

func RequireCallbackToken(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		provided := c.Query("token")
		if secret == "" || len(provided) != len(secret) || subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid provider callback token"})
			return
		}
		c.Next()
	}
}
