package grpcserver

import (
	"context"
	"errors"
	"time"

	"ehub/grocery/services"
	"ehub/platform/auth"
	grocerypb "ehub/proto/grocery"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	grocerypb.UnimplementedGroceryServiceServer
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
		return status.Error(codes.NotFound, "grocery record not found")
	case errors.Is(err, services.ErrPaymentUnavailable):
		return status.Error(codes.Unavailable, err.Error())
	case errors.Is(err, services.ErrStoreUnavailable),
		errors.Is(err, services.ErrOutOfStock),
		errors.Is(err, services.ErrOrderNotCancellable),
		errors.Is(err, services.ErrOrderNotPayable),
		errors.Is(err, services.ErrOrderExpired),
		errors.Is(err, services.ErrInsufficientFunds),
		errors.Is(err, services.ErrPaymentRejected):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return status.Error(codes.Internal, "grocery request failed")
	}
}

func toStore(value services.Store) *grocerypb.Store {
	return &grocerypb.Store{
		Id: value.ID, MerchantId: value.MerchantID, Name: value.Name,
		Description: value.Description, Address: value.Address, City: value.City,
		Latitude: value.Latitude, Longitude: value.Longitude, HasLocation: value.HasLocation,
		LogoUrl: value.LogoURL, BannerUrl: value.BannerURL,
		Rating: value.Rating, ReviewCount: int32(value.ReviewCount),
		Status: value.Status, CreatedAt: value.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: value.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func toProduct(value services.Product) *grocerypb.Product {
	return &grocerypb.Product{
		Id: value.ID, BusinessId: value.BusinessID, Name: value.Name,
		Description: value.Description, Price: value.Price, Currency: value.Currency,
		ImageUrl: value.ImageURL, Unit: value.Unit, StockQuantity: int32(value.StockQuantity),
		Category: value.Category, IsAvailable: value.IsAvailable,
		CreatedAt: value.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: value.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func toOrder(value services.Order) *grocerypb.Order {
	items := make([]*grocerypb.OrderItem, 0, len(value.Items))
	for _, item := range value.Items {
		items = append(items, &grocerypb.OrderItem{
			ProductId: item.ProductID, Name: item.Name, UnitPrice: item.UnitPrice,
			Quantity: int32(item.Quantity), LineTotal: item.LineTotal,
		})
	}
	return &grocerypb.Order{
		Id: value.ID, UserId: value.UserID, StoreId: value.StoreID,
		StoreName: value.StoreName, Status: value.Status, PaymentStatus: value.PaymentStatus,
		Subtotal: value.Subtotal, DeliveryFee: value.DeliveryFee, Total: value.Total,
		Currency: value.Currency, RecipientName: value.RecipientName,
		RecipientPhone: value.RecipientPhone, AddressLine: value.AddressLine,
		City: value.City, Latitude: optionalFloat(value.Latitude),
		Longitude: optionalFloat(value.Longitude), Notes: value.Notes, Items: items,
		PaymentTransactionId: value.PaymentTransactionID, CancelReason: value.CancelReason,
		PaidAt: formatTime(value.PaidAt), ExpiresAt: value.ExpiresAt.UTC().Format(time.RFC3339),
		CreatedAt:     value.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:     value.UpdatedAt.UTC().Format(time.RFC3339),
		StockReserved: value.StockReserved,
	}
}

func optionalFloat(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

func formatTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func callerID(ctx context.Context) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok || userID == "" {
		return "", status.Error(codes.Unauthenticated, "missing session token")
	}
	return userID, nil
}

func (s *Server) ListStores(ctx context.Context, req *grocerypb.ListStoresRequest) (*grocerypb.ListStoresResponse, error) {
	stores, total, err := s.service.ListStores(ctx, req.GetCity(), req.GetQuery(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*grocerypb.Store, 0, len(stores))
	for _, store := range stores {
		out = append(out, toStore(store))
	}
	return &grocerypb.ListStoresResponse{Stores: out, Total: int32(total)}, nil
}

func (s *Server) GetStore(ctx context.Context, req *grocerypb.GetStoreRequest) (*grocerypb.GetStoreResponse, error) {
	store, err := s.service.GetStore(ctx, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &grocerypb.GetStoreResponse{Store: toStore(store)}, nil
}

func (s *Server) ListProducts(ctx context.Context, req *grocerypb.ListProductsRequest) (*grocerypb.ListProductsResponse, error) {
	products, total, err := s.service.ListProducts(
		ctx, req.GetBusinessId(), req.GetCategory(), req.GetQuery(),
		int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*grocerypb.Product, 0, len(products))
	for _, product := range products {
		out = append(out, toProduct(product))
	}
	return &grocerypb.ListProductsResponse{Products: out, Total: int32(total)}, nil
}

func (s *Server) GetProduct(ctx context.Context, req *grocerypb.GetProductRequest) (*grocerypb.GetProductResponse, error) {
	product, err := s.service.GetProduct(ctx, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &grocerypb.GetProductResponse{Product: toProduct(product)}, nil
}

func (s *Server) CreateStore(ctx context.Context, req *grocerypb.CreateStoreRequest) (*grocerypb.CreateStoreResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	store, err := s.service.CreateStore(ctx, services.StoreInput{
		MerchantID: req.GetMerchantId(), Name: req.GetName(),
		Description: req.GetDescription(), Address: req.GetAddress(), City: req.GetCity(),
		Latitude: req.GetLatitude(), Longitude: req.GetLongitude(), HasLocation: req.GetHasLocation(),
		LogoURL: req.GetLogoUrl(), BannerURL: req.GetBannerUrl(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &grocerypb.CreateStoreResponse{Store: toStore(store)}, nil
}

func (s *Server) CreateProduct(ctx context.Context, req *grocerypb.CreateProductRequest) (*grocerypb.CreateProductResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	product, err := s.service.CreateProduct(ctx, services.ProductInput{
		BusinessID: req.GetBusinessId(), Name: req.GetName(),
		Description: req.GetDescription(), Price: req.GetPrice(), Currency: req.GetCurrency(),
		ImageURL: req.GetImageUrl(), Unit: req.GetUnit(),
		StockQuantity: int(req.GetStockQuantity()), Category: req.GetCategory(),
		IsAvailable: req.GetIsAvailable(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &grocerypb.CreateProductResponse{Product: toProduct(product)}, nil
}

func (s *Server) CreateOrder(ctx context.Context, req *grocerypb.CreateOrderRequest) (*grocerypb.CreateOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]services.OrderLineInput, 0, len(req.GetItems()))
	for _, item := range req.GetItems() {
		items = append(items, services.OrderLineInput{ProductID: item.GetProductId(), Quantity: int(item.GetQuantity())})
	}
	order, err := s.service.CreateOrder(ctx, userID, services.CreateOrderInput{
		StoreID: req.GetStoreId(), Items: items, RecipientName: req.GetRecipientName(),
		RecipientPhone: req.GetRecipientPhone(), AddressLine: req.GetAddressLine(),
		City: req.GetCity(), Latitude: optionalFloatPointer(req.GetLatitude(), req.GetHasLocation()),
		Longitude: optionalFloatPointer(req.GetLongitude(), req.GetHasLocation()), Notes: req.GetNotes(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &grocerypb.CreateOrderResponse{Order: toOrder(order)}, nil
}

func (s *Server) ListMyOrders(ctx context.Context, req *grocerypb.ListMyOrdersRequest) (*grocerypb.ListMyOrdersResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	orders, err := s.service.ListMyOrders(ctx, userID, int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*grocerypb.Order, 0, len(orders))
	for _, order := range orders {
		out = append(out, toOrder(order))
	}
	return &grocerypb.ListMyOrdersResponse{Orders: out}, nil
}

func (s *Server) GetOrder(ctx context.Context, req *grocerypb.GetOrderRequest) (*grocerypb.GetOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.service.GetOrder(ctx, userID, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &grocerypb.GetOrderResponse{Order: toOrder(order)}, nil
}

func (s *Server) CancelOrder(ctx context.Context, req *grocerypb.CancelOrderRequest) (*grocerypb.CancelOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.service.CancelOrder(ctx, userID, req.GetId(), req.GetReason())
	if err != nil {
		return nil, mapError(err)
	}
	return &grocerypb.CancelOrderResponse{Order: toOrder(order)}, nil
}

func (s *Server) PayOrder(ctx context.Context, req *grocerypb.PayOrderRequest) (*grocerypb.PayOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.service.PayOrder(ctx, userID, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &grocerypb.PayOrderResponse{Order: toOrder(order)}, nil
}

func optionalFloatPointer(value float64, hasLocation bool) *float64 {
	if !hasLocation {
		return nil
	}
	return &value
}
