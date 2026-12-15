// Package walletclient lets liquor-service debit the caller's wallet over gRPC.
// It forwards the end user's session token; wallet-service re-validates it and
// debits only that user's account.
package walletclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ehub/clients"
	"ehub/liquor/services"
	"ehub/platform/auth"
	walletpb "ehub/proto/wallet"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Client struct {
	clients *clients.Clients
}

func New(addr string) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("WALLET_GRPC_ADDR is required")
	}
	serviceClients, err := clients.New(clients.Config{
		Wallet:  addr,
		Timeout: 10 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &Client{clients: serviceClients}, nil
}

// Debit returns the wallet transaction id. The caller-supplied idempotency key
// must be stable for the logical payment so retries are safe.
func (c *Client) Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (string, error) {
	token := auth.SessionTokenFromContext(ctx)
	if token == "" {
		return "", errors.New("session token missing from liquor request")
	}
	outCtx := clients.WithSessionToken(ctx, token)
	response, err := c.clients.Wallet.Debit(outCtx, &walletpb.DebitRequest{
		UserId:         userID,
		Amount:         amount,
		Currency:       currency,
		Source:         source,
		Reference:      reference,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return "", mapError(err)
	}
	transaction := response.GetTransaction()
	if transaction == nil || transaction.GetId() == "" {
		return "", fmt.Errorf("%w: wallet returned no transaction", services.ErrPaymentRejected)
	}
	return transaction.GetId(), nil
}

func (c *Client) Close() error {
	if c == nil || c.clients == nil {
		return nil
	}
	return c.clients.Close()
}

func mapError(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return fmt.Errorf("%w: %v", services.ErrPaymentRejected, err)
	}
	message := strings.TrimSpace(st.Message())
	lower := strings.ToLower(message)
	switch st.Code() {
	case codes.FailedPrecondition, codes.NotFound:
		if strings.Contains(lower, "wallet not found") {
			return fmt.Errorf("%w: no wallet account; top up first", services.ErrInsufficientFunds)
		}
		if strings.Contains(lower, "insufficient funds") {
			return fmt.Errorf("%w: %s", services.ErrInsufficientFunds, message)
		}
		return fmt.Errorf("%w: %s", services.ErrPaymentRejected, message)
	case codes.Unavailable, codes.DeadlineExceeded:
		return fmt.Errorf("%w: %s", services.ErrPaymentUnavailable, message)
	default:
		return fmt.Errorf("%w: %s", services.ErrPaymentRejected, message)
	}
}
