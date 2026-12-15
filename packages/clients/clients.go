package clients

import (
	"fmt"

	authpb "ehub/proto/auth"
	cinemapb "ehub/proto/cinema"
	dispatchpb "ehub/proto/dispatch"
	estaypb "ehub/proto/estay"
	foodpb "ehub/proto/food"
	fulfillmentpb "ehub/proto/fulfillment"
	grocerypb "ehub/proto/grocery"
	identitypb "ehub/proto/identity"
	liquorpb "ehub/proto/liquor"
	marketplacepb "ehub/proto/marketplace"
	merchantpb "ehub/proto/merchant"
	travelpb "ehub/proto/travel"
	walletpb "ehub/proto/wallet"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Clients aggregates a gRPC client for every ecosystem service over shared,
// lazily-connected channels. Services with an empty address are skipped, so a
// caller may configure only the dependencies it actually uses. Use one instance
// per process and Close it on shutdown.
type Clients struct {
	Auth        authpb.AuthServiceClient
	Wallet      walletpb.WalletServiceClient
	Dispatch    dispatchpb.DispatchServiceClient
	Fulfillment fulfillmentpb.FulfillmentServiceClient
	MarketB2B   marketplacepb.MarketplaceB2BServiceClient
	MarketC2C   marketplacepb.MarketplaceC2CServiceClient
	Estay       estaypb.EstayServiceClient
	Merchant    merchantpb.MerchantServiceClient
	Cinema      cinemapb.CinemaServiceClient
	Travel      travelpb.ScheduledTravelServiceClient
	Food        foodpb.FoodServiceClient
	Grocery     grocerypb.GroceryServiceClient
	Identity    identitypb.IdentityServiceClient
	Liquor      liquorpb.LiquorServiceClient

	conns []*grpc.ClientConn
}

// New dials every service configured in cfg. Channels connect lazily, so a
// service that is briefly unavailable does not prevent construction.
func New(cfg Config) (*Clients, error) {
	clients := &Clients{}
	targets := []struct {
		name   string
		target string
		assign func(*grpc.ClientConn)
	}{
		{"auth service", cfg.Auth, func(cc *grpc.ClientConn) { clients.Auth = authpb.NewAuthServiceClient(cc) }},
		{"wallet service", cfg.Wallet, func(cc *grpc.ClientConn) { clients.Wallet = walletpb.NewWalletServiceClient(cc) }},
		{"dispatch service", cfg.Dispatch, func(cc *grpc.ClientConn) { clients.Dispatch = dispatchpb.NewDispatchServiceClient(cc) }},
		{"fulfillment service", cfg.Fulfillment, func(cc *grpc.ClientConn) { clients.Fulfillment = fulfillmentpb.NewFulfillmentServiceClient(cc) }},
		{"marketplace-b2b service", cfg.MarketB2B, func(cc *grpc.ClientConn) { clients.MarketB2B = marketplacepb.NewMarketplaceB2BServiceClient(cc) }},
		{"marketplace-c2c service", cfg.MarketC2C, func(cc *grpc.ClientConn) { clients.MarketC2C = marketplacepb.NewMarketplaceC2CServiceClient(cc) }},
		{"estay service", cfg.Estay, func(cc *grpc.ClientConn) { clients.Estay = estaypb.NewEstayServiceClient(cc) }},
		{"merchant service", cfg.Merchant, func(cc *grpc.ClientConn) { clients.Merchant = merchantpb.NewMerchantServiceClient(cc) }},
		{"cinema service", cfg.Cinema, func(cc *grpc.ClientConn) { clients.Cinema = cinemapb.NewCinemaServiceClient(cc) }},
		{"travel service", cfg.Travel, func(cc *grpc.ClientConn) { clients.Travel = travelpb.NewScheduledTravelServiceClient(cc) }},
		{"food service", cfg.Food, func(cc *grpc.ClientConn) { clients.Food = foodpb.NewFoodServiceClient(cc) }},
		{"grocery service", cfg.Grocery, func(cc *grpc.ClientConn) { clients.Grocery = grocerypb.NewGroceryServiceClient(cc) }},
		{"identity service", cfg.Identity, func(cc *grpc.ClientConn) { clients.Identity = identitypb.NewIdentityServiceClient(cc) }},
		{"liquor service", cfg.Liquor, func(cc *grpc.ClientConn) { clients.Liquor = liquorpb.NewLiquorServiceClient(cc) }},
	}
	for _, target := range targets {
		if target.target == "" {
			continue
		}
		conn, err := clients.dial(cfg, target.target)
		if err != nil {
			clients.Close()
			return nil, fmt.Errorf("dial %s: %w", target.name, err)
		}
		target.assign(conn)
	}
	return clients, nil
}

func (c *Clients) dial(cfg Config, target string) (*grpc.ClientConn, error) {
	conn, err := grpc.NewClient(target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(UnaryClientInterceptor(cfg.Timeout)),
	)
	if err != nil {
		return nil, err
	}
	c.conns = append(c.conns, conn)
	return conn, nil
}

// Close closes every underlying connection.
func (c *Clients) Close() error {
	var firstErr error
	for _, conn := range c.conns {
		if conn == nil {
			continue
		}
		if err := conn.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
