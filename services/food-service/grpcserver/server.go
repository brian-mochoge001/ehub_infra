package grpcserver

import (
	"context"
	"errors"
	"time"

	"ehub/food/services"
	"ehub/platform/auth"
	foodpb "ehub/proto/food"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	foodpb.UnimplementedFoodServiceServer
	service *services.Service
}

func New(service *services.Service) *Server {
	return &Server{service: service}
}

func requireAdmin(ctx context.Context) error {
	if !auth.HasRole(ctx, "admin") && !auth.HasRole(ctx, "executive_admin") {
		return status.Error(codes.PermissionDenied, "admin role required")
	}
	return nil
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, services.ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrNotFound):
		return status.Error(codes.NotFound, "food catalogue record not found")
	case errors.Is(err, services.ErrRestaurantUnavailable):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, services.ErrOutOfStock),
		errors.Is(err, services.ErrOrderNotCancellable),
		errors.Is(err, services.ErrOrderNotPayable),
		errors.Is(err, services.ErrOrderExpired),
		errors.Is(err, services.ErrInsufficientFunds),
		errors.Is(err, services.ErrPaymentRejected):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, services.ErrPaymentUnavailable):
		return status.Error(codes.Unavailable, err.Error())
	default:
		return status.Error(codes.Internal, "food service request failed")
	}
}

func callerID(ctx context.Context) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok || userID == "" {
		return "", status.Error(codes.Unauthenticated, "missing session token")
	}
	return userID, nil
}

func toRestaurant(value services.Restaurant) *foodpb.Restaurant {
	return &foodpb.Restaurant{
		Id: value.ID, MerchantId: value.MerchantID, Name: value.Name,
		Description: value.Description, Address: value.Address, City: value.City,
		Latitude: value.Latitude, Longitude: value.Longitude, HasLocation: value.HasLocation,
		LogoUrl: value.LogoURL, BannerUrl: value.BannerURL,
		Rating: value.Rating, ReviewCount: int32(value.ReviewCount),
		Status: value.Status, CreatedAt: value.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: value.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func toMenuItem(value services.MenuItem) *foodpb.MenuItem {
	return &foodpb.MenuItem{
		Id: value.ID, BusinessId: value.BusinessID, Name: value.Name,
		Description: value.Description, Price: value.Price, Currency: value.Currency,
		Category: value.Category, ImageUrls: value.ImageURLs, IsAvailable: value.IsAvailable,
		CreatedAt:      value.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:      value.UpdatedAt.UTC().Format(time.RFC3339),
		RestaurantName: value.RestaurantName,
		StockQuantity:  int32(value.StockQuantity),
	}
}

func toFoodOrder(value services.Order) *foodpb.FoodOrder {
	items := make([]*foodpb.FoodOrderItem, 0, len(value.Items))
	for _, item := range value.Items {
		items = append(items, &foodpb.FoodOrderItem{
			MenuItemId: item.MenuItemID,
			Name:       item.Name,
			UnitPrice:  item.UnitPrice,
			Quantity:   int32(item.Quantity),
			LineTotal:  item.LineTotal,
		})
	}
	return &foodpb.FoodOrder{
		Id: value.ID, UserId: value.UserID, RestaurantId: value.RestaurantID,
		RestaurantName: value.RestaurantName, Status: value.Status,
		PaymentStatus: value.PaymentStatus, Subtotal: value.Subtotal,
		DeliveryFee: value.DeliveryFee, Total: value.Total, Currency: value.Currency,
		DeliveryAddress: value.DeliveryAddress, DeliveryCity: value.DeliveryCity,
		DeliveryLatitude: value.DeliveryLatitude, DeliveryLongitude: value.DeliveryLongitude,
		Notes: value.Notes, Items: items, PaymentTransactionId: value.PaymentTransactionID,
		DispatchStatus: value.DispatchStatus, DispatchDeliveryId: value.DispatchDeliveryID,
		DispatchError: value.DispatchError, CancelReason: value.CancelReason,
		PaidAt:    formatTime(value.PaidAt),
		ExpiresAt: value.ExpiresAt.UTC().Format(time.RFC3339),
		CreatedAt: value.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: value.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func formatTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func (s *Server) ListRestaurants(ctx context.Context, req *foodpb.ListRestaurantsRequest) (*foodpb.ListRestaurantsResponse, error) {
	restaurants, total, err := s.service.ListRestaurants(
		ctx, req.GetCity(), req.GetQuery(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*foodpb.Restaurant, 0, len(restaurants))
	for _, restaurant := range restaurants {
		out = append(out, toRestaurant(restaurant))
	}
	return &foodpb.ListRestaurantsResponse{Restaurants: out, Total: int32(total)}, nil
}

func (s *Server) GetRestaurant(ctx context.Context, req *foodpb.GetRestaurantRequest) (*foodpb.GetRestaurantResponse, error) {
	restaurant, err := s.service.GetRestaurant(ctx, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &foodpb.GetRestaurantResponse{Restaurant: toRestaurant(restaurant)}, nil
}

func (s *Server) ListMenuItems(ctx context.Context, req *foodpb.ListMenuItemsRequest) (*foodpb.ListMenuItemsResponse, error) {
	items, total, err := s.service.ListMenuItems(
		ctx, req.GetBusinessId(), req.GetCategory(), req.GetQuery(),
		int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*foodpb.MenuItem, 0, len(items))
	for _, item := range items {
		out = append(out, toMenuItem(item))
	}
	return &foodpb.ListMenuItemsResponse{Items: out, Total: int32(total)}, nil
}

func (s *Server) GetMenuItem(ctx context.Context, req *foodpb.GetMenuItemRequest) (*foodpb.GetMenuItemResponse, error) {
	item, err := s.service.GetMenuItem(ctx, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &foodpb.GetMenuItemResponse{Item: toMenuItem(item)}, nil
}

func (s *Server) CreateRestaurant(ctx context.Context, req *foodpb.CreateRestaurantRequest) (*foodpb.CreateRestaurantResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	restaurant, err := s.service.CreateRestaurant(ctx, services.RestaurantInput{
		MerchantID: req.GetMerchantId(), Name: req.GetName(),
		Description: req.GetDescription(), Address: req.GetAddress(), City: req.GetCity(),
		Latitude: req.GetLatitude(), Longitude: req.GetLongitude(), HasLocation: req.GetHasLocation(),
		LogoURL: req.GetLogoUrl(), BannerURL: req.GetBannerUrl(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &foodpb.CreateRestaurantResponse{Restaurant: toRestaurant(restaurant)}, nil
}

func (s *Server) CreateMenuItem(ctx context.Context, req *foodpb.CreateMenuItemRequest) (*foodpb.CreateMenuItemResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	item, err := s.service.CreateMenuItem(ctx, services.MenuItemInput{
		BusinessID: req.GetBusinessId(), Name: req.GetName(),
		Description: req.GetDescription(), Price: req.GetPrice(), Currency: req.GetCurrency(),
		Category: req.GetCategory(), ImageURLs: req.GetImageUrls(), IsAvailable: req.GetIsAvailable(),
		StockQuantity: int(req.GetStockQuantity()),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &foodpb.CreateMenuItemResponse{Item: toMenuItem(item)}, nil
}

func (s *Server) CreateOrder(ctx context.Context, req *foodpb.CreateOrderRequest) (*foodpb.CreateOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	lines := make([]services.OrderLineInput, 0, len(req.GetItems()))
	for _, item := range req.GetItems() {
		lines = append(lines, services.OrderLineInput{
			MenuItemID: item.GetMenuItemId(),
			Quantity:   int(item.GetQuantity()),
		})
	}
	order, err := s.service.CreateOrder(ctx, userID, services.CreateOrderInput{
		RestaurantID: req.GetRestaurantId(), Items: lines,
		DeliveryAddress: req.GetDeliveryAddress(), DeliveryCity: req.GetDeliveryCity(),
		DeliveryLatitude: req.GetDeliveryLatitude(), DeliveryLongitude: req.GetDeliveryLongitude(),
		Notes: req.GetNotes(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &foodpb.CreateOrderResponse{Order: toFoodOrder(order)}, nil
}

func (s *Server) ListMyOrders(ctx context.Context, req *foodpb.ListMyOrdersRequest) (*foodpb.ListMyOrdersResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	orders, err := s.service.ListMyOrders(ctx, userID, int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*foodpb.FoodOrder, 0, len(orders))
	for _, order := range orders {
		out = append(out, toFoodOrder(order))
	}
	return &foodpb.ListMyOrdersResponse{Orders: out}, nil
}

func (s *Server) GetOrder(ctx context.Context, req *foodpb.GetOrderRequest) (*foodpb.GetOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.service.GetOrder(ctx, userID, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &foodpb.GetOrderResponse{Order: toFoodOrder(order)}, nil
}

func (s *Server) CancelOrder(ctx context.Context, req *foodpb.CancelOrderRequest) (*foodpb.CancelOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.service.CancelOrder(ctx, userID, req.GetId(), req.GetReason())
	if err != nil {
		return nil, mapError(err)
	}
	return &foodpb.CancelOrderResponse{Order: toFoodOrder(order)}, nil
}

func (s *Server) PayOrder(ctx context.Context, req *foodpb.PayOrderRequest) (*foodpb.PayOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.service.PayOrder(ctx, userID, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &foodpb.PayOrderResponse{Order: toFoodOrder(order)}, nil
}
