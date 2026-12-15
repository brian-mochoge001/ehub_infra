package identityclient

import (
	"context"
	"errors"
	"strings"
	"time"

	"ehub/clients"
	"ehub/liquor/services"
	"ehub/platform/auth"
	identitypb "ehub/proto/identity"
)

type Client struct {
	clients *clients.Clients
}

func New(addr string) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("IDENTITY_GRPC_ADDR is required")
	}
	serviceClients, err := clients.New(clients.Config{
		Identity: addr,
		Timeout:  5 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &Client{clients: serviceClients}, nil
}

func (c *Client) Check(ctx context.Context, _ string) (services.Eligibility, error) {
	token := auth.SessionTokenFromContext(ctx)
	if token == "" {
		return services.Eligibility{}, errors.New("session token missing from liquor request")
	}
	outCtx := clients.WithSessionToken(ctx, token)
	response, err := c.clients.Identity.CheckLiquorEligibility(outCtx, &identitypb.CheckLiquorEligibilityRequest{})
	if err != nil {
		return services.Eligibility{}, err
	}
	return services.Eligibility{
		Eligible:         response.GetEligible(),
		Status:           response.GetStatus(),
		Reason:           response.GetReason(),
		VerificationID:   response.GetVerificationId(),
		VerifiedFullName: response.GetVerifiedFullName(),
	}, nil
}

func (c *Client) Close() error {
	if c == nil || c.clients == nil {
		return nil
	}
	return c.clients.Close()
}
