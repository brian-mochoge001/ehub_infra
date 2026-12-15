// Package dispatchclient hands paid liquor orders to dispatch without exposing
// the liquor database to the dispatch service.
package dispatchclient

import (
	"context"
	"errors"
	"strings"
	"time"

	"ehub/clients"
	"ehub/liquor/services"
	"ehub/platform/auth"
	dispatchpb "ehub/proto/dispatch"
)

type Client struct {
	clients *clients.Clients
}

func New(addr string) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("DISPATCH_GRPC_ADDR is required")
	}
	serviceClients, err := clients.New(clients.Config{
		Dispatch: addr,
		Timeout:  10 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &Client{clients: serviceClients}, nil
}

func (c *Client) RequestDelivery(ctx context.Context, userID string, order services.DispatchOrder) (services.DispatchResult, error) {
	if strings.TrimSpace(userID) == "" || auth.SessionTokenFromContext(ctx) == "" {
		return services.DispatchResult{}, errors.New("authenticated liquor session is required")
	}
	ctx = clients.WithSessionToken(ctx, auth.SessionTokenFromContext(ctx))
	response, err := c.clients.Dispatch.RequestDelivery(ctx, &dispatchpb.RequestDeliveryRequest{
		ParentOrderId: order.OrderID,
		LiquorOrder: &dispatchpb.LiquorOrderDelivery{
			OrderId:          order.OrderID,
			MerchantId:       order.MerchantID,
			MerchantName:     order.MerchantName,
			RecipientName:    order.RecipientName,
			PickupLatitude:   order.Pickup.Latitude,
			PickupLongitude:  order.Pickup.Longitude,
			DropoffLatitude:  order.Dropoff.Latitude,
			DropoffLongitude: order.Dropoff.Longitude,
			TotalAmount:      order.TotalAmount,
			Currency:         order.Currency,
		},
	})
	if err != nil {
		return services.DispatchResult{}, err
	}
	deliveries := response.GetDeliveries()
	if len(deliveries) == 0 || deliveries[0].GetId() == "" {
		return services.DispatchResult{}, errors.New("dispatch returned no delivery")
	}
	return services.DispatchResult{
		DeliveryID: deliveries[0].GetId(),
		Status:     response.GetStatus(),
	}, nil
}

func (c *Client) Close() error {
	if c == nil || c.clients == nil {
		return nil
	}
	return c.clients.Close()
}
