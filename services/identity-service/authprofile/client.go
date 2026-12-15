package authprofile

import (
	"context"
	"errors"
	"strings"
	"time"

	"ehub/clients"
	"ehub/identity/services"
	"ehub/platform/auth"
	authpb "ehub/proto/auth"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type Client struct {
	conn *grpc.ClientConn
	auth authpb.AuthServiceClient
}

func New(addr string) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("AUTH_GRPC_ADDR is required")
	}
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(clients.UnaryClientInterceptor(5*time.Second)),
	)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, auth: authpb.NewAuthServiceClient(conn)}, nil
}

func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *Client) GetProfile(ctx context.Context, userID string) (services.AccountProfile, error) {
	token := auth.SessionTokenFromContext(ctx)
	if token == "" {
		return services.AccountProfile{}, errors.New("session token missing from identity request")
	}
	outCtx := clients.WithSessionToken(ctx, token)
	profile, err := c.auth.GetUserProfile(outCtx, &authpb.GetUserProfileRequest{UserId: userID})
	if err != nil {
		return services.AccountProfile{}, err
	}
	return services.AccountProfile{
		UserID:    profile.GetUserId(),
		FirstName: profile.GetFirstName(),
		LastName:  profile.GetLastName(),
	}, nil
}
