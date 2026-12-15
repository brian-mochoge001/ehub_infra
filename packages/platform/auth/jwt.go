// Package auth holds the session-JWT primitives shared by every eHub Go
// service: token generation/validation plus the Gin middleware and gRPC
// interceptor that guard the HTTP and gRPC transports.
//
// Session tokens are short-lived HS256 JWTs issued by services/auth-service
// after a Firebase ID token has been verified. Keeping a single implementation
// here removes the per-service copies of this logic and makes the security
// properties (algorithm pinning, secret handling) consistent everywhere.
package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

// DefaultTTL is how long a token issued by Generate remains valid.
const DefaultTTL = 7 * 24 * time.Hour

var (
	// ErrNoSecret is returned when a Validator is built without a secret.
	ErrNoSecret = errors.New("auth: JWT secret is not configured")
	// ErrInvalidToken is returned when a token fails validation.
	ErrInvalidToken = errors.New("auth: invalid session token")
)

// Claims is the payload carried by an eHub session JWT.
type Claims struct {
	UserID string   `json:"user_id"`
	Roles  []string `json:"roles"`
	jwt.RegisteredClaims
}

// Validator signs and verifies session JWTs with a shared HMAC secret.
type Validator struct {
	key []byte
	ttl time.Duration
}

// NewValidator builds a Validator. An empty secret is rejected so that services
// fail fast rather than silently accepting forged tokens.
func NewValidator(secret string) (*Validator, error) {
	if secret == "" {
		return nil, ErrNoSecret
	}
	return &Validator{key: []byte(secret), ttl: DefaultTTL}, nil
}

// Generate issues a signed session token for a user.
func (v *Validator) Generate(userID string, roles []string) (string, error) {
	claims := &Claims{
		UserID: userID,
		Roles:  roles,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(v.ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(v.key)
}

// Parse verifies a token and returns its claims. Only HS256 is accepted, which
// prevents algorithm-confusion attacks.
func (v *Validator) Parse(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, jwt.ErrSignatureInvalid
		}
		return v.key, nil
	})
	if err != nil || token == nil || !token.Valid || claims.UserID == "" {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
