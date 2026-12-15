package utils

import (
	"sync"

	"ehub/platform/auth"
)

// devJWTSecret mirrors the development default used across the ecosystem. It is
// only in effect until SetJWTSecret is called with the configured value.
const devJWTSecret = "ehub-dev-secret-change-me"

var (
	secretMu  sync.RWMutex
	validator = mustValidator(devJWTSecret)
)

func mustValidator(secret string) *auth.Validator {
	v, err := auth.NewValidator(secret)
	if err != nil {
		panic(err)
	}
	return v
}

// SetJWTSecret configures the shared session-JWT signer/verifier.
func SetJWTSecret(secret string) {
	if secret == "" {
		return
	}
	v, err := auth.NewValidator(secret)
	if err != nil {
		return
	}
	secretMu.Lock()
	validator = v
	secretMu.Unlock()
}

func activeValidator() *auth.Validator {
	secretMu.RLock()
	defer secretMu.RUnlock()
	return validator
}

// Claims is the session-JWT payload shared across the ecosystem.
type Claims = auth.Claims

// GenerateJWT issues a signed session token for a user.
func GenerateJWT(userID string, roles []string) (string, error) {
	return activeValidator().Generate(userID, roles)
}

// ValidateJWT verifies a session token and returns its claims.
func ValidateJWT(tokenString string) (*auth.Claims, error) {
	return activeValidator().Parse(tokenString)
}
