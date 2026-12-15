package auth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// Gin context keys under which the authenticated identity is stored.
const (
	GinContextUserID = "user_id"
	GinContextRoles  = "roles"
)

// GinConfig controls which request carriers are accepted for the session token.
type GinConfig struct {
	// AllowQuery additionally accepts the token from the "token" query parameter.
	// Off by default so tokens are not placed in URLs (and logs) unnecessarily.
	AllowQuery bool
}

// GinMiddleware authenticates the session token carried in the Authorization
// header (Bearer) or the session_token cookie and stores the user id and roles
// in the Gin context.
func (v *Validator) GinMiddleware(configs ...GinConfig) gin.HandlerFunc {
	config := GinConfig{}
	if len(configs) > 0 {
		config = configs[0]
	}
	return func(c *gin.Context) {
		query := ""
		if config.AllowQuery {
			query = c.Query("token")
		}
		token := TokenFromGin(c, query)
		claims, err := v.Parse(token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
			return
		}
		c.Request = c.Request.WithContext(WithSessionToken(c.Request.Context(), token))
		c.Set(GinContextUserID, claims.UserID)
		c.Set(GinContextRoles, claims.Roles)
		c.Next()
	}
}

// GinSession is a convenience wrapper that builds the standard session
// middleware from a raw secret. A missing secret yields a handler that rejects
// every request, so misconfiguration fails closed.
func GinSession(secret string, configs ...GinConfig) gin.HandlerFunc {
	validator, err := NewValidator(secret)
	if err != nil {
		return DenyAll()
	}
	return validator.GinMiddleware(configs...)
}

// DenyAll rejects every request; used when authentication cannot be configured.
func DenyAll() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authentication is not configured"})
	}
}

// GinRequireRole aborts with 403 unless the authenticated user holds one of the
// given roles. It must run after GinMiddleware/GinSession.
func GinRequireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		granted, _ := c.Value(GinContextRoles).([]string)
		for _, have := range granted {
			for _, want := range roles {
				if have == want {
					c.Next()
					return
				}
			}
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "insufficient role"})
	}
}

// TokenFromGin extracts a session token from the request. query is optional and
// only supplied by callers that opt into query-parameter tokens.
func TokenFromGin(c *gin.Context, query string) string {
	cookie := ""
	if value, err := c.Cookie("session_token"); err == nil {
		cookie = value
	}
	return TokenFromRequest(c.GetHeader("Authorization"), cookie, query)
}

// TokenFromRequest extracts a session token from the supported carriers,
// preferring the Authorization header, then the cookie, then the query value.
func TokenFromRequest(header, cookie, query string) string {
	if token := bearer(header); token != "" {
		return token
	}
	if token := strings.TrimSpace(cookie); token != "" {
		return token
	}
	return strings.TrimSpace(query)
}

func bearer(header string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		return ""
	}
	if len(header) > 7 && strings.EqualFold(header[:7], "bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return header
}
