package integrations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ehub/clients"
	"ehub/food/services"
	"ehub/platform/auth"
	dispatchpb "ehub/proto/dispatch"
	walletpb "ehub/proto/wallet"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Clients struct {
	services *clients.Clients
}

func New(walletAddress, dispatchAddress string) (*Clients, error) {
	serviceClients, err := clients.New(clients.Config{
		Wallet: walletAddress, Dispatch: dispatchAddress, Timeout: 10 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &Clients{services: serviceClients}, nil
}

func (c *Clients) Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (string, error) {
	token := auth.SessionTokenFromContext(ctx)
	if token == "" {
		return "", errors.New("session token missing from food request")
	}
	response, err := c.services.Wallet.Debit(clients.WithSessionToken(ctx, token), &walletpb.DebitRequest{
		UserId: userID, Amount: amount, Currency: currency, Source: source,
		Reference: reference, IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return "", mapWalletError(err)
	}
	transaction := response.GetTransaction()
	if transaction == nil || transaction.GetId() == "" {
		return "", fmt.Errorf("%w: wallet returned no transaction", services.ErrPaymentRejected)
	}
	return transaction.GetId(), nil
}

func (c *Clients) RequestDelivery(ctx context.Context, order services.Order) (string, error) {
	token := auth.SessionTokenFromContext(ctx)
	if token == "" {
		return "", errors.New("session token missing from food request")
	}
	merchantID := order.MerchantID
	if merchantID == "" {
		merchantID = order.RestaurantID
	}
	response, err := c.services.Dispatch.RequestDelivery(clients.WithSessionToken(ctx, token), &dispatchpb.RequestDeliveryRequest{
		ParentOrderId: order.ID,
		FoodOrder: &dispatchpb.FoodOrderDelivery{
			OrderId: order.ID, MerchantId: merchantID, MerchantName: order.RestaurantName,
			PickupLatitude: order.PickupLatitude, PickupLongitude: order.PickupLongitude,
			DropoffLatitude: order.DeliveryLatitude, DropoffLongitude: order.DeliveryLongitude,
			TotalAmount: order.Total, Currency: order.Currency,
		},
	})
	if err != nil {
		return "", err
	}
	for _, delivery := range response.GetDeliveries() {
		if delivery.GetId() != "" {
			return delivery.GetId(), nil
		}
	}
	return "", errors.New("dispatch returned no delivery")
}

func (c *Clients) ListOrderDeliveries(ctx context.Context, orderID string) (string, error) {
	token := auth.SessionTokenFromContext(ctx)
	if token == "" {
		return "", errors.New("session token missing from food request")
	}
	response, err := c.services.Dispatch.ListOrderDeliveries(clients.WithSessionToken(ctx, token), &dispatchpb.ListOrderDeliveriesRequest{
		ParentOrderId: orderID,
	})
	if err != nil {
		return "", err
	}
	for _, delivery := range response.GetDeliveries() {
		if delivery.GetId() != "" && delivery.GetStatus() != "cancelled" {
			return delivery.GetId(), nil
		}
	}
	return "", nil
}

func (c *Clients) Close() error {
	if c == nil || c.services == nil {
		return nil
	}
	return c.services.Close()
}

func mapWalletError(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return fmt.Errorf("%w: %v", services.ErrPaymentRejected, err)
	}
	message := strings.TrimSpace(st.Message())
	lower := strings.ToLower(message)
	switch st.Code() {
	case codes.FailedPrecondition, codes.NotFound:
		if strings.Contains(lower, "wallet not found") || strings.Contains(lower, "insufficient funds") {
			return fmt.Errorf("%w: %s", services.ErrInsufficientFunds, message)
		}
		return fmt.Errorf("%w: %s", services.ErrPaymentRejected, message)
	case codes.Unavailable, codes.DeadlineExceeded:
		return fmt.Errorf("%w: %s", services.ErrPaymentUnavailable, message)
	default:
		return fmt.Errorf("%w: %s", services.ErrPaymentRejected, message)
	}
}
