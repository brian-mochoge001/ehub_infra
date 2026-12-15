package auth

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type claimsContextKey struct{}
type sessionTokenContextKey struct{}

// WithSessionToken stores the raw session token on the context so a service can
// forward it to another service over gRPC. The token is never logged here.
func WithSessionToken(ctx context.Context, token string) context.Context {
	if token == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionTokenContextKey{}, token)
}

// SessionTokenFromContext returns the raw session token attached by the Gin
// middleware or gRPC interceptor. Callers must treat it as a secret.
func SessionTokenFromContext(ctx context.Context) string {
	token, _ := ctx.Value(sessionTokenContextKey{}).(string)
	return token
}

// UnaryInterceptor authenticates the session token carried in the incoming
// metadata ("authorization: Bearer <token>" or "session_token") and stores the
// claims in the context. Methods named in public are served without a token —
// use it for the login/token-introspection and public read endpoints.
func (v *Validator) UnaryInterceptor(public ...string) grpc.UnaryServerInterceptor {
	publicMethods := make(map[string]struct{}, len(public))
	for _, method := range public {
		publicMethods[method] = struct{}{}
	}
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		if _, ok := publicMethods[info.FullMethod]; ok {
			return handler(ctx, req)
		}
		token := TokenFromMetadata(ctx)
		if token == "" {
			return nil, status.Error(codes.Unauthenticated, "missing session token")
		}
		claims, err := v.Parse(token)
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid session token")
		}
		ctx = WithSessionToken(ctx, token)
		return handler(context.WithValue(ctx, claimsContextKey{}, claims), req)
	}
}

// TokenFromMetadata reads a bearer token from the incoming gRPC metadata.
func TokenFromMetadata(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	for _, key := range []string{"authorization", "session_token"} {
		for _, value := range md.Get(key) {
			if token := bearer(value); token != "" {
				return token
			}
		}
	}
	return ""
}

// ClaimsFromContext returns the claims attached by UnaryInterceptor.
func ClaimsFromContext(ctx context.Context) (*Claims, bool) {
	claims, ok := ctx.Value(claimsContextKey{}).(*Claims)
	return claims, ok
}

// UserIDFromContext returns the authenticated user id, if any.
func UserIDFromContext(ctx context.Context) (string, bool) {
	claims, ok := ClaimsFromContext(ctx)
	if !ok || claims.UserID == "" {
		return "", false
	}
	return claims.UserID, true
}

// HasRole reports whether the authenticated user holds the given role.
func HasRole(ctx context.Context, role string) bool {
	claims, ok := ClaimsFromContext(ctx)
	if !ok {
		return false
	}
	for _, have := range claims.Roles {
		if have == role {
			return true
		}
	}
	return false
}
