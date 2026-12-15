package clients

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestUnaryClientInterceptorForwardsTokenAndDeadline(t *testing.T) {
	interceptor := UnaryClientInterceptor(2 * time.Second)

	var (
		authorization string
		sessionToken  string
		hadDeadline   bool
	)
	invoker := func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		md, _ := metadata.FromOutgoingContext(ctx)
		if values := md.Get("authorization"); len(values) > 0 {
			authorization = values[0]
		}
		if values := md.Get("session_token"); len(values) > 0 {
			sessionToken = values[0]
		}
		_, hadDeadline = ctx.Deadline()
		return nil
	}

	ctx := WithSessionToken(context.Background(), "abc.def.ghi")
	if err := interceptor(ctx, "/svc/Method", nil, nil, nil, invoker); err != nil {
		t.Fatalf("interceptor: %v", err)
	}
	if authorization != "Bearer abc.def.ghi" {
		t.Fatalf("authorization metadata = %q", authorization)
	}
	if sessionToken != "abc.def.ghi" {
		t.Fatalf("session_token metadata = %q", sessionToken)
	}
	if !hadDeadline {
		t.Fatal("expected a default deadline to be applied")
	}
}

func TestUnaryClientInterceptorWithoutToken(t *testing.T) {
	interceptor := UnaryClientInterceptor(time.Second)
	var present bool
	invoker := func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		md, _ := metadata.FromOutgoingContext(ctx)
		present = len(md.Get("authorization")) > 0
		return nil
	}
	if err := interceptor(context.Background(), "/svc/Method", nil, nil, nil, invoker); err != nil {
		t.Fatalf("interceptor: %v", err)
	}
	if present {
		t.Fatal("authorization metadata should be absent without a session token")
	}
}

func TestUnaryClientInterceptorKeepsCallerDeadline(t *testing.T) {
	interceptor := UnaryClientInterceptor(time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var remaining time.Duration
	invoker := func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("caller deadline was dropped")
		}
		remaining = time.Until(deadline)
		return nil
	}
	if err := interceptor(ctx, "/svc/Method", nil, nil, nil, invoker); err != nil {
		t.Fatalf("interceptor: %v", err)
	}
	if remaining > 3*time.Second {
		t.Fatalf("caller deadline was overridden: remaining = %s", remaining)
	}
}

func TestDefaultConfigHasEveryAddress(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Auth == "" || cfg.Wallet == "" || cfg.Dispatch == "" ||
		cfg.Fulfillment == "" || cfg.MarketB2B == "" || cfg.MarketC2C == "" ||
		cfg.Estay == "" || cfg.Merchant == "" || cfg.Cinema == "" {
		t.Fatalf("default config has empty addresses: %+v", cfg)
	}
}
