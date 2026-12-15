package grpcserver

import (
	"context"
	"errors"
	"time"

	"ehub/liquor/services"
	"ehub/platform/auth"
	liquorpb "ehub/proto/liquor"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	liquorpb.UnimplementedLiquorServiceServer
	svc *services.Service
}

func New(svc *services.Service) *Server {
	return &Server{svc: svc}
}

func (s *Server) ListCategories(ctx context.Context, _ *liquorpb.ListCategoriesRequest) (*liquorpb.ListCategoriesResponse, error) {
	categories, err := s.svc.ListCategories(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*liquorpb.LiquorCategory, 0, len(categories))
	for _, category := range categories {
		out = append(out, &liquorpb.LiquorCategory{
			Id:        category.ID,
			Slug:      category.Slug,
			Name:      category.Name,
			GroupName: category.GroupName,
			SortOrder: int32(category.SortOrder),
		})
	}
	return &liquorpb.ListCategoriesResponse{Categories: out}, nil
}

func (s *Server) ListStores(ctx context.Context, req *liquorpb.ListStoresRequest) (*liquorpb.ListStoresResponse, error) {
	stores, err := s.svc.ListStores(ctx, req.GetCity(), req.GetQuery(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*liquorpb.LiquorStore, 0, len(stores))
	for _, store := range stores {
		out = append(out, toProtoStore(store))
	}
	return &liquorpb.ListStoresResponse{Stores: out}, nil
}

func (s *Server) ListProducts(ctx context.Context, req *liquorpb.ListProductsRequest) (*liquorpb.ListProductsResponse, error) {
	products, err := s.svc.ListProducts(ctx, req.GetStoreId(), req.GetCategorySlug(), req.GetQuery(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*liquorpb.LiquorProduct, 0, len(products))
	for _, product := range products {
		out = append(out, toProtoProduct(product))
	}
	return &liquorpb.ListProductsResponse{Products: out}, nil
}

func (s *Server) GetProduct(ctx context.Context, req *liquorpb.GetProductRequest) (*liquorpb.GetProductResponse, error) {
	product, err := s.svc.GetProduct(ctx, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.GetProductResponse{Product: toProtoProduct(product)}, nil
}

func (s *Server) CreateOrder(ctx context.Context, req *liquorpb.CreateOrderRequest) (*liquorpb.CreateOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]services.OrderLineInput, 0, len(req.GetItems()))
	for _, item := range req.GetItems() {
		items = append(items, services.OrderLineInput{
			ProductID: item.GetProductId(),
			Quantity:  int(item.GetQuantity()),
		})
	}
	order, err := s.svc.CreateOrder(ctx, userID, services.CreateOrderInput{
		StoreID:        req.GetStoreId(),
		Items:          items,
		RecipientName:  req.GetRecipientName(),
		RecipientPhone: req.GetRecipientPhone(),
		AddressLine:    req.GetAddressLine(),
		City:           req.GetCity(),
		Latitude:       optionalFloat(req.GetLatitude()),
		Longitude:      optionalFloat(req.GetLongitude()),
		Notes:          req.GetNotes(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.CreateOrderResponse{Order: toProtoOrder(order)}, nil
}

func (s *Server) ListMyOrders(ctx context.Context, req *liquorpb.ListMyOrdersRequest) (*liquorpb.ListMyOrdersResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	orders, err := s.svc.ListMyOrders(ctx, userID, int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*liquorpb.LiquorOrder, 0, len(orders))
	for _, order := range orders {
		out = append(out, toProtoOrder(order))
	}
	return &liquorpb.ListMyOrdersResponse{Orders: out}, nil
}

func (s *Server) GetOrder(ctx context.Context, req *liquorpb.GetOrderRequest) (*liquorpb.GetOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.svc.GetOrder(ctx, userID, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.GetOrderResponse{Order: toProtoOrder(order)}, nil
}

func (s *Server) CancelOrder(ctx context.Context, req *liquorpb.CancelOrderRequest) (*liquorpb.CancelOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.svc.CancelOrder(ctx, userID, req.GetId(), req.GetReason())
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.CancelOrderResponse{Order: toProtoOrder(order)}, nil
}

func (s *Server) PayOrder(ctx context.Context, req *liquorpb.PayOrderRequest) (*liquorpb.PayOrderResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.svc.PayOrder(ctx, userID, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.PayOrderResponse{Order: toProtoOrder(order)}, nil
}

func (s *Server) RequestOrderDelivery(ctx context.Context, req *liquorpb.RequestOrderDeliveryRequest) (*liquorpb.RequestOrderDeliveryResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.svc.RequestOrderDelivery(ctx, userID, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.RequestOrderDeliveryResponse{Order: toProtoOrder(order)}, nil
}

func (s *Server) CreateStore(ctx context.Context, req *liquorpb.CreateStoreRequest) (*liquorpb.CreateStoreResponse, error) {
	if !isAdmin(ctx) {
		return nil, status.Error(codes.PermissionDenied, "admin role required")
	}
	store, err := s.svc.CreateStore(ctx, services.CreateStoreInput{
		MerchantID:  req.GetMerchantId(),
		Name:        req.GetName(),
		Description: req.GetDescription(),
		Address:     req.GetAddress(),
		City:        req.GetCity(),
		Phone:       req.GetPhone(),
		Latitude:    optionalFloat(req.GetLatitude()),
		Longitude:   optionalFloat(req.GetLongitude()),
		ImageURL:    req.GetImageUrl(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.CreateStoreResponse{Store: toProtoStore(store)}, nil
}

func (s *Server) CreateProduct(ctx context.Context, req *liquorpb.CreateProductRequest) (*liquorpb.CreateProductResponse, error) {
	if !isAdmin(ctx) {
		return nil, status.Error(codes.PermissionDenied, "admin role required")
	}
	product, err := s.svc.CreateProduct(ctx, services.CreateProductInput{
		StoreID:       req.GetStoreId(),
		CategorySlug:  req.GetCategorySlug(),
		Name:          req.GetName(),
		Brand:         req.GetBrand(),
		Description:   req.GetDescription(),
		VolumeML:      int(req.GetVolumeMl()),
		ABV:           optionalFloat(req.GetAbv()),
		PriceKes:      req.GetPriceKes(),
		StockQuantity: int(req.GetStockQuantity()),
		ImageURL:      req.GetImageUrl(),
		Status:        req.GetStatus(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.CreateProductResponse{Product: toProtoProduct(product)}, nil
}

func (s *Server) UpdateProductStock(ctx context.Context, req *liquorpb.UpdateProductStockRequest) (*liquorpb.UpdateProductStockResponse, error) {
	if !isAdmin(ctx) {
		return nil, status.Error(codes.PermissionDenied, "admin role required")
	}
	product, err := s.svc.UpdateProductStock(ctx, services.UpdateStockInput{
		ProductID:     req.GetId(),
		StockQuantity: int(req.GetStockQuantity()),
		Status:        req.GetStatus(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &liquorpb.UpdateProductStockResponse{Product: toProtoProduct(product)}, nil
}

func callerID(ctx context.Context) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok || userID == "" {
		return "", status.Error(codes.Unauthenticated, "missing session token")
	}
	return userID, nil
}

func isAdmin(ctx context.Context) bool {
	return auth.HasRole(ctx, "admin") || auth.HasRole(ctx, "executive_admin")
}

func toProtoStore(store services.Store) *liquorpb.LiquorStore {
	return &liquorpb.LiquorStore{
		Id:          store.ID,
		MerchantId:  store.MerchantID,
		Name:        store.Name,
		Description: store.Description,
		Address:     store.Address,
		City:        store.City,
		Phone:       store.Phone,
		Latitude:    floatValue(store.Latitude),
		Longitude:   floatValue(store.Longitude),
		ImageUrl:    store.ImageURL,
		Status:      store.Status,
	}
}

func toProtoProduct(product services.Product) *liquorpb.LiquorProduct {
	return &liquorpb.LiquorProduct{
		Id:            product.ID,
		StoreId:       product.StoreID,
		CategoryId:    product.CategoryID,
		CategorySlug:  product.CategorySlug,
		Name:          product.Name,
		Brand:         product.Brand,
		Description:   product.Description,
		VolumeMl:      int32(product.VolumeML),
		Abv:           floatValue(product.ABV),
		PriceKes:      product.PriceKes,
		Currency:      product.Currency,
		StockQuantity: int32(product.StockQuantity),
		ImageUrl:      product.ImageURL,
		Status:        product.Status,
	}
}

func toProtoOrder(order services.Order) *liquorpb.LiquorOrder {
	items := make([]*liquorpb.LiquorOrderItem, 0, len(order.Items))
	for _, item := range order.Items {
		items = append(items, &liquorpb.LiquorOrderItem{
			ProductId:    item.ProductID,
			Name:         item.Name,
			Brand:        item.Brand,
			UnitPriceKes: item.UnitPriceKes,
			Quantity:     int32(item.Quantity),
			LineTotalKes: item.LineTotalKes,
		})
	}
	return &liquorpb.LiquorOrder{
		Id:                     order.ID,
		UserId:                 order.UserID,
		StoreId:                order.StoreID,
		StoreName:              order.StoreName,
		Status:                 order.Status,
		PaymentStatus:          order.PaymentStatus,
		SubtotalKes:            order.SubtotalKes,
		DeliveryFeeKes:         order.DeliveryFeeKes,
		TotalKes:               order.TotalKes,
		Currency:               order.Currency,
		RecipientName:          order.RecipientName,
		RecipientPhone:         order.RecipientPhone,
		AddressLine:            order.AddressLine,
		City:                   order.City,
		Latitude:               floatValue(order.Latitude),
		Longitude:              floatValue(order.Longitude),
		Notes:                  order.Notes,
		IdentityVerificationId: order.IdentityVerificationID,
		Items:                  items,
		PaymentTransactionId:   order.PaymentTransactionID,
		PaidAt:                 formatOptionalTime(order.PaidAt),
		DispatchStatus:         order.DispatchStatus,
		DispatchDeliveryId:     order.DispatchDeliveryID,
		ExpiresAt:              order.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		CreatedAt:              order.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:              order.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format("2006-01-02T15:04:05Z07:00")
}

func optionalFloat(value float64) *float64 {
	if value == 0 {
		return nil
	}
	return &value
}

func floatValue(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

func mapError(err error) error {
	switch {
	case errors.Is(err, services.ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, services.ErrKYCRequired), errors.Is(err, services.ErrRecipientMismatch):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, services.ErrKYCUnavailable):
		return status.Error(codes.Unavailable, "identity verification is unavailable")
	case errors.Is(err, services.ErrPaymentUnavailable):
		return status.Error(codes.Unavailable, err.Error())
	case errors.Is(err, services.ErrDispatchUnavailable):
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
		return status.Error(codes.Internal, "liquor operation failed")
	}
}
