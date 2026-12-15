package main

import (
	"context"
	"net"
	"testing"

	"ehub/clients"
	"ehub/platform/auth"
	walletpb "ehub/proto/wallet"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// walletStub is a minimal WalletService that mirrors the real service's
// identity rules: it derives the user from the authenticated context.
type walletStub struct {
	walletpb.UnimplementedWalletServiceServer
}

func (walletStub) GetBalance(ctx context.Context, req *walletpb.GetBalanceRequest) (*walletpb.GetBalanceResponse, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing authenticated user")
	}
	if req.GetUserId() != "" && req.GetUserId() != userID {
		return nil, status.Error(codes.PermissionDenied, "cannot act on behalf of another user")
	}
	return &walletpb.GetBalanceResponse{UserId: userID, Currency: "KES", AvailableBalance: 42}, nil
}

// TestClientPropagatesSessionTokenToServer exercises the full path: the client
// interceptor attaches the token, the server interceptor validates it, and the
// service resolves the caller's identity from it.
func TestClientPropagatesSessionTokenToServer(t *testing.T) {
	validator, err := auth.NewValidator("integration-test-secret-long-enough")
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor()))
	walletpb.RegisterWalletServiceServer(server, walletStub{})
	go func() {
		_ = server.Serve(listener)
	}()
	defer server.Stop()

	cfg := clients.DefaultConfig()
	cfg.Auth, cfg.Dispatch, cfg.Fulfillment, cfg.MarketB2B, cfg.MarketC2C, cfg.Estay = "", "", "", "", "", ""
	cfg.Wallet = "passthrough:///" + listener.Addr().String()

	serviceClients, err := clients.New(cfg)
	if err != nil {
		t.Fatalf("clients.New: %v", err)
	}
	defer serviceClients.Close()

	token, err := validator.Generate("user-9", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}

	// With a token the call succeeds and the service sees the real user.
	ctx := clients.WithSessionToken(context.Background(), token)
	response, err := serviceClients.Wallet.GetBalance(ctx, &walletpb.GetBalanceRequest{UserId: "user-9"})
	if err != nil {
		t.Fatalf("GetBalance with token: %v", err)
	}
	if response.GetUserId() != "user-9" || response.GetAvailableBalance() != 42 {
		t.Fatalf("unexpected response: %+v", response)
	}

	// Without a token the server rejects the call.
	if _, err := serviceClients.Wallet.GetBalance(context.Background(), &walletpb.GetBalanceRequest{UserId: "user-9"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("missing token: code = %v, want Unauthenticated", status.Code(err))
	}
}
