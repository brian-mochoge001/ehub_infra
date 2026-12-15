package handlers

import (
	"net/http"

	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

// RequireDriverSession requires a valid session JWT whose claims include the
// driver role, then records the authenticated identity in the context.
func RequireDriverSession(secret string) gin.HandlerFunc {
	validator, err := auth.NewValidator(secret)
	if err != nil {
		return auth.DenyAll()
	}
	return func(c *gin.Context) {
		claims, err := validator.Parse(auth.TokenFromGin(c, ""))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
			return
		}
		for _, role := range claims.Roles {
			if role == "driver" {
				c.Set(auth.GinContextUserID, claims.UserID)
				c.Set(auth.GinContextRoles, claims.Roles)
				c.Next()
				return
			}
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "driver role required"})
	}
}

// RequireSession rejects requests without a valid session JWT.
func RequireSession(secret string) gin.HandlerFunc {
	return auth.GinSession(secret)
}
