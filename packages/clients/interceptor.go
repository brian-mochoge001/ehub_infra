// Package clients provides typed gRPC clients for the eHub services, plus the
// connection and interceptor plumbing shared by every caller.
//
// Services talk to each other over gRPC using the bindings in packages/proto.
// Callers attach the end user's session token to the context with
// WithSessionToken; UnaryClientInterceptor then forwards it to the downstream
// service, which re-validates it with packages/platform/auth.
package clients

import (
	"context"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type sessionTokenKey struct{}

// WithSessionToken returns a context carrying the session token that the client
// interceptor forwards to downstream services. An empty token is ignored.
func WithSessionToken(ctx context.Context, token string) context.Context {
	if token == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionTokenKey{}, token)
}

// SessionToken returns the session token stored on the context, if any.
func SessionToken(ctx context.Context) string {
	token, _ := ctx.Value(sessionTokenKey{}).(string)
	return token
}

// UnaryClientInterceptor forwards the session token (when present) as the
// outgoing `authorization: Bearer <token>` and `session_token` metadata, and
// applies a default deadline when the caller has not set one. A non-positive
// timeout disables the default deadline.
func UnaryClientInterceptor(timeout time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if timeout > 0 {
			if _, ok := ctx.Deadline(); !ok {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}
		}
		if token := SessionToken(ctx); token != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token, "session_token", token)
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}
