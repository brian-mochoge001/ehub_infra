package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ehub/clients"
	"ehub/platform/auth"
	authpb "ehub/proto/auth"
	dispatchpb "ehub/proto/dispatch"
	marketplacepb "ehub/proto/marketplace"
	merchantpb "ehub/proto/merchant"
	walletpb "ehub/proto/wallet"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const gatewayTestSecret = "gateway-test-secret-that-is-long-enough"

type fakeWalletClient struct {
	walletpb.WalletServiceClient
	balance    *walletpb.GetBalanceResponse
	balanceErr error
	tx         *walletpb.ListTransactionsResponse
	txErr      error
}

func (f *fakeWalletClient) GetBalance(context.Context, *walletpb.GetBalanceRequest, ...grpc.CallOption) (*walletpb.GetBalanceResponse, error) {
	return f.balance, f.balanceErr
}

func (f *fakeWalletClient) ListTransactions(context.Context, *walletpb.ListTransactionsRequest, ...grpc.CallOption) (*walletpb.ListTransactionsResponse, error) {
	return f.tx, f.txErr
}

type fakeDispatchClient struct {
	dispatchpb.DispatchServiceClient
	status       *dispatchpb.SetDriverAvailabilityResponse
	businesses   *dispatchpb.NearbyBusinessesResponse
	delivery     *dispatchpb.RequestDeliveryResponse
	tasks        *dispatchpb.ListDriverTasksResponse
	place        *dispatchpb.GetPlaceResponse
	vehicleTypes *dispatchpb.ListVehicleTypesResponse
	rateTrip     *dispatchpb.RateTripRequest
}

func (f *fakeDispatchClient) ListVehicleTypes(context.Context, *dispatchpb.ListVehicleTypesRequest, ...grpc.CallOption) (*dispatchpb.ListVehicleTypesResponse, error) {
	return f.vehicleTypes, nil
}

func (f *fakeDispatchClient) SetDriverAvailability(context.Context, *dispatchpb.SetDriverAvailabilityRequest, ...grpc.CallOption) (*dispatchpb.SetDriverAvailabilityResponse, error) {
	return f.status, nil
}

func (f *fakeDispatchClient) NearbyBusinesses(context.Context, *dispatchpb.NearbyBusinessesRequest, ...grpc.CallOption) (*dispatchpb.NearbyBusinessesResponse, error) {
	return f.businesses, nil
}

func (f *fakeDispatchClient) GetPlace(context.Context, *dispatchpb.GetPlaceRequest, ...grpc.CallOption) (*dispatchpb.GetPlaceResponse, error) {
	return f.place, nil
}

func (f *fakeDispatchClient) RequestDelivery(context.Context, *dispatchpb.RequestDeliveryRequest, ...grpc.CallOption) (*dispatchpb.RequestDeliveryResponse, error) {
	return f.delivery, nil
}

func (f *fakeDispatchClient) ListDriverTasks(context.Context, *dispatchpb.ListDriverTasksRequest, ...grpc.CallOption) (*dispatchpb.ListDriverTasksResponse, error) {
	return f.tasks, nil
}

func (f *fakeDispatchClient) RateTrip(_ context.Context, req *dispatchpb.RateTripRequest, _ ...grpc.CallOption) (*dispatchpb.RateTripResponse, error) {
	f.rateTrip = req
	return &dispatchpb.RateTripResponse{
		Rating:  &dispatchpb.Rating{Id: "rating-1", Service: "ride", ReferenceId: req.GetTripId(), Score: req.GetScore()},
		Summary: &dispatchpb.RatingSummary{SubjectUserId: "driver-1", SubjectRole: "driver", Count: 1, AverageScore: float64(req.GetScore())},
	}, nil
}

type fakeB2BClient struct {
	marketplacepb.MarketplaceB2BServiceClient
	products    *marketplacepb.ListProductsResponse
	productsReq *marketplacepb.ListProductsRequest
	brands      *marketplacepb.ListBrandsResponse
	brandsReq   *marketplacepb.ListBrandsRequest
	models      *marketplacepb.ListModelsResponse
	modelsReq   *marketplacepb.ListModelsRequest
}

func (f *fakeB2BClient) ListProducts(_ context.Context, req *marketplacepb.ListProductsRequest, _ ...grpc.CallOption) (*marketplacepb.ListProductsResponse, error) {
	f.productsReq = req
	return f.products, nil
}

func (f *fakeB2BClient) ListBrands(_ context.Context, req *marketplacepb.ListBrandsRequest, _ ...grpc.CallOption) (*marketplacepb.ListBrandsResponse, error) {
	f.brandsReq = req
	return f.brands, nil
}

func (f *fakeB2BClient) ListModels(_ context.Context, req *marketplacepb.ListModelsRequest, _ ...grpc.CallOption) (*marketplacepb.ListModelsResponse, error) {
	f.modelsReq = req
	return f.models, nil
}

type fakeAuthClient struct {
	authpb.AuthServiceClient
	sync *authpb.SyncUserResponse
}

func (f *fakeAuthClient) SyncUser(context.Context, *authpb.SyncUserRequest, ...grpc.CallOption) (*authpb.SyncUserResponse, error) {
	return f.sync, nil
}

type fakeMerchantGatewayClient struct {
	merchantpb.MerchantServiceClient
	merchant          *merchantpb.Merchant
	capability        *merchantpb.Capability
	document          *merchantpb.Document
	queue             *merchantpb.ListVerificationQueueResponse
	review            *merchantpb.GetVerificationReviewResponse
	updateReq         *merchantpb.UpdateCapabilityStatusRequest
	documentReq       *merchantpb.AddMerchantDocumentRequest
	documentReviewReq *merchantpb.ReviewMerchantDocumentRequest
	staff             *merchantpb.StaffMember
	inviteStaffReq    *merchantpb.InviteMerchantStaffRequest
	listStaffReq      *merchantpb.ListMerchantStaffRequest
	updateStaffReq    *merchantpb.UpdateMerchantStaffRequest
	acceptInviteReq   *merchantpb.AcceptMerchantStaffInvitationRequest
}

func (f *fakeMerchantGatewayClient) GetMerchant(context.Context, *merchantpb.GetMerchantRequest, ...grpc.CallOption) (*merchantpb.GetMerchantResponse, error) {
	return &merchantpb.GetMerchantResponse{Merchant: f.merchant}, nil
}

func (f *fakeMerchantGatewayClient) UpdateCapabilityStatus(_ context.Context, req *merchantpb.UpdateCapabilityStatusRequest, _ ...grpc.CallOption) (*merchantpb.UpdateCapabilityStatusResponse, error) {
	f.updateReq = req
	return &merchantpb.UpdateCapabilityStatusResponse{Capability: f.capability}, nil
}

func (f *fakeMerchantGatewayClient) AddMerchantDocument(_ context.Context, req *merchantpb.AddMerchantDocumentRequest, _ ...grpc.CallOption) (*merchantpb.AddMerchantDocumentResponse, error) {
	f.documentReq = req
	return &merchantpb.AddMerchantDocumentResponse{Document: f.document}, nil
}

func (f *fakeMerchantGatewayClient) ReviewMerchantDocument(_ context.Context, req *merchantpb.ReviewMerchantDocumentRequest, _ ...grpc.CallOption) (*merchantpb.ReviewMerchantDocumentResponse, error) {
	f.documentReviewReq = req
	return &merchantpb.ReviewMerchantDocumentResponse{Document: f.document}, nil
}

func (f *fakeMerchantGatewayClient) ListVerificationQueue(context.Context, *merchantpb.ListVerificationQueueRequest, ...grpc.CallOption) (*merchantpb.ListVerificationQueueResponse, error) {
	return f.queue, nil
}

func (f *fakeMerchantGatewayClient) GetVerificationReview(context.Context, *merchantpb.GetVerificationReviewRequest, ...grpc.CallOption) (*merchantpb.GetVerificationReviewResponse, error) {
	return f.review, nil
}

func (f *fakeMerchantGatewayClient) InviteMerchantStaff(_ context.Context, req *merchantpb.InviteMerchantStaffRequest, _ ...grpc.CallOption) (*merchantpb.InviteMerchantStaffResponse, error) {
	f.inviteStaffReq = req
	return &merchantpb.InviteMerchantStaffResponse{Staff: f.staff}, nil
}

func (f *fakeMerchantGatewayClient) ListMerchantStaff(_ context.Context, req *merchantpb.ListMerchantStaffRequest, _ ...grpc.CallOption) (*merchantpb.ListMerchantStaffResponse, error) {
	f.listStaffReq = req
	return &merchantpb.ListMerchantStaffResponse{Staff: []*merchantpb.StaffMember{f.staff}}, nil
}

func (f *fakeMerchantGatewayClient) UpdateMerchantStaff(_ context.Context, req *merchantpb.UpdateMerchantStaffRequest, _ ...grpc.CallOption) (*merchantpb.UpdateMerchantStaffResponse, error) {
	f.updateStaffReq = req
	return &merchantpb.UpdateMerchantStaffResponse{Staff: f.staff}, nil
}

func (f *fakeMerchantGatewayClient) AcceptMerchantStaffInvitation(_ context.Context, req *merchantpb.AcceptMerchantStaffInvitationRequest, _ ...grpc.CallOption) (*merchantpb.AcceptMerchantStaffInvitationResponse, error) {
	f.acceptInviteReq = req
	return &merchantpb.AcceptMerchantStaffInvitationResponse{Staff: f.staff}, nil
}

func newTestGateway(wallet *fakeWalletClient, dispatch *fakeDispatchClient, b2b *fakeB2BClient, authClient *fakeAuthClient) *Gateway {
	return New(&clients.Clients{
		Auth:      authClient,
		Wallet:    wallet,
		Dispatch:  dispatch,
		MarketB2B: b2b,
	})
}

func newTestRouter(t *testing.T, gateway *Gateway) (*gin.Engine, *auth.Validator) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	validator, err := auth.NewValidator(gatewayTestSecret)
	if err != nil {
		t.Fatalf("NewValidator: %v", err)
	}
	engine := gin.New()
	gateway.Register(engine.Group("/api/v1/gateway"), validator)
	return engine, validator
}

func do(engine *gin.Engine, method, target, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

func doJSON(engine *gin.Engine, method, target, token, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

func TestPublicRouteRendersProtoFieldNames(t *testing.T) {
	gateway := newTestGateway(nil, nil, &fakeB2BClient{
		products: &marketplacepb.ListProductsResponse{
			Products: []*marketplacepb.Product{{Id: "p1", Name: "Widget", Price: "10.00"}},
		},
	}, nil)
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/marketplace/products", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, recorder.Body.String())
	}
	products, _ := body["products"].([]any)
	if len(products) != 1 {
		t.Fatalf("products = %v", body["products"])
	}
	product, _ := products[0].(map[string]any)
	if product["name"] != "Widget" || product["id"] != "p1" {
		t.Fatalf("product = %v", product)
	}
}

func TestListProductsPassesCatalogueFilters(t *testing.T) {
	b2b := &fakeB2BClient{
		products: &marketplacepb.ListProductsResponse{Total: 3},
	}
	gateway := newTestGateway(nil, nil, b2b, nil)
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodGet,
		"/api/v1/gateway/marketplace/products?category_id=cat-1&brand_id=brand-1&model_id=model-1&q=galaxy&on_sale=true&normal_sale=true&flash_sale=true&featured=true&min_price=100&max_price=500&sort=discount&limit=5&offset=10",
		"")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}

	req := b2b.productsReq
	if req == nil {
		t.Fatal("ListProducts was not called")
	}
	if req.GetCategoryId() != "cat-1" || req.GetBrandId() != "brand-1" || req.GetModelId() != "model-1" {
		t.Fatalf("catalogue ids = %q/%q/%q", req.GetCategoryId(), req.GetBrandId(), req.GetModelId())
	}
	if !req.GetIncludeDescendants() {
		t.Fatal("include_descendants should default to true when category_id is set")
	}
	if !req.GetOnSale() || !req.GetNormalSale() || !req.GetIsFlashSale() || !req.GetIsFeatured() {
		t.Fatalf("promotion flags = on_sale:%v normal:%v flash:%v featured:%v", req.GetOnSale(), req.GetNormalSale(), req.GetIsFlashSale(), req.GetIsFeatured())
	}
	if req.GetSearch() != "galaxy" || req.GetSort() != "discount" {
		t.Fatalf("search/sort = %q/%q", req.GetSearch(), req.GetSort())
	}
	if req.GetMinPrice() != "100" || req.GetMaxPrice() != "500" {
		t.Fatalf("price range = %q/%q", req.GetMinPrice(), req.GetMaxPrice())
	}
	if req.GetLimit() != 5 || req.GetOffset() != 10 {
		t.Fatalf("pagination = %d/%d", req.GetLimit(), req.GetOffset())
	}
}

func TestBrandAndModelRoutesPassCategoryScope(t *testing.T) {
	b2b := &fakeB2BClient{
		brands: &marketplacepb.ListBrandsResponse{Brands: []*marketplacepb.Brand{{Id: "brand-1", Name: "Samsung"}}},
		models: &marketplacepb.ListModelsResponse{Models: []*marketplacepb.ProductModel{{Id: "model-1", Name: "Galaxy S24"}}},
	}
	gateway := newTestGateway(nil, nil, b2b, nil)
	engine, _ := newTestRouter(t, gateway)

	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/marketplace/brands?category_id=cat-1", ""); recorder.Code != http.StatusOK {
		t.Fatalf("brands status = %d (%s)", recorder.Code, recorder.Body.String())
	}
	if b2b.brandsReq.GetCategoryId() != "cat-1" || !b2b.brandsReq.GetIncludeDescendants() {
		t.Fatalf("brand request = %+v", b2b.brandsReq)
	}

	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/marketplace/models?brand_id=brand-1&category_id=cat-1", ""); recorder.Code != http.StatusOK {
		t.Fatalf("models status = %d (%s)", recorder.Code, recorder.Body.String())
	}
	if b2b.modelsReq.GetBrandId() != "brand-1" || b2b.modelsReq.GetCategoryId() != "cat-1" {
		t.Fatalf("model request = %+v", b2b.modelsReq)
	}
}

func TestSecuredRouteRequiresToken(t *testing.T) {
	gateway := newTestGateway(&fakeWalletClient{balance: &walletpb.GetBalanceResponse{}}, nil, nil, nil)
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/wallet/balance", "")
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
}

func TestPublicRoutesUseRateLimiters(t *testing.T) {
	gateway := newTestGateway(nil, &fakeDispatchClient{}, nil, nil)
	gateway.WithRateLimiters(
		func(c *gin.Context) { c.AbortWithStatus(http.StatusTooManyRequests) },
		func(c *gin.Context) { c.AbortWithStatus(http.StatusTooManyRequests) },
	)
	engine, _ := newTestRouter(t, gateway)

	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/vehicle-types", ""); recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("discovery status = %d, want 429", recorder.Code)
	}
	if recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/auth/sync", "", "{}"); recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("auth status = %d, want 429", recorder.Code)
	}
	// Secured routes keep their JWT gate; the public limiter must not wrap them.
	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/wallet/balance", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("secured status = %d, want 401", recorder.Code)
	}
}

func TestGRPCStatusMapsToHTTP(t *testing.T) {
	gateway := newTestGateway(&fakeWalletClient{balanceErr: status.Error(codes.NotFound, "wallet account not found")}, nil, nil, nil)
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := do(engine, http.MethodGet, "/api/v1/gateway/wallet/balance", token)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["error"] != "wallet account not found" {
		t.Fatalf("error = %v", body["error"])
	}
}

func TestDriverRouteEnforcesRole(t *testing.T) {
	gateway := newTestGateway(nil, &fakeDispatchClient{
		status: &dispatchpb.SetDriverAvailabilityResponse{Status: "online"},
	}, nil, nil)
	engine, validator := newTestRouter(t, gateway)

	userToken, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	driverToken, err := validator.Generate("driver-1", []string{"driver"})
	if err != nil {
		t.Fatal(err)
	}

	if recorder := do(engine, http.MethodPut, "/api/v1/gateway/dispatch/driver/status", userToken); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-driver status = %d, want 403", recorder.Code)
	}
	if recorder := do(engine, http.MethodPut, "/api/v1/gateway/dispatch/driver/status", driverToken); recorder.Code != http.StatusOK {
		t.Fatalf("driver status = %d, want 200", recorder.Code)
	}
}

func TestHomeAggregatesPartials(t *testing.T) {
	gateway := newTestGateway(&fakeWalletClient{
		balance: &walletpb.GetBalanceResponse{UserId: "user-1", Currency: "KES", AvailableBalance: 1200},
		txErr:   status.Error(codes.Unavailable, "wallet ledger offline"),
	}, nil, nil, nil)
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := do(engine, http.MethodGet, "/api/v1/gateway/me/home", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["wallet"] == nil {
		t.Fatalf("wallet section missing: %v", body)
	}
	if body["transactions_error"] != "wallet ledger offline" {
		t.Fatalf("transactions_error = %v", body["transactions_error"])
	}
}

func TestSyncUserSetsSessionCookie(t *testing.T) {
	gateway := newTestGateway(nil, nil, nil, &fakeAuthClient{
		sync: &authpb.SyncUserResponse{UserId: "user-1", Email: "a@b.c", SessionToken: "issued.jwt.here"},
	})
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodPost, "/api/v1/gateway/auth/sync", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	found := false
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == sessionCookieName && cookie.Value == "issued.jwt.here" {
			found = true
		}
	}
	if !found {
		t.Fatalf("session cookie not set: %v", recorder.Header().Get("Set-Cookie"))
	}
}

func TestNearbyBusinessesIsPublic(t *testing.T) {
	gateway := newTestGateway(nil, &fakeDispatchClient{
		businesses: &dispatchpb.NearbyBusinessesResponse{
			Businesses: []*dispatchpb.NearbyBusiness{{Id: "b1", Name: "Grocer", MiniserviceType: "grocery"}},
		},
	}, nil, nil)
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/nearby-businesses?lat=1.5&lng=2.5&service_type=grocery", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	businesses, _ := body["businesses"].([]any)
	if len(businesses) != 1 {
		t.Fatalf("businesses = %v", body["businesses"])
	}
}

func TestVehicleTypesIsPublic(t *testing.T) {
	gateway := newTestGateway(nil, &fakeDispatchClient{
		vehicleTypes: &dispatchpb.ListVehicleTypesResponse{
			VehicleTypes: []*dispatchpb.VehicleType{
				{Key: "ev_bike", Name: "EV Bike", VehicleClass: "BIKE", PassengerCapacity: 1},
				{Key: "economy", Name: "Economy", VehicleClass: "CAR", PassengerCapacity: 4},
			},
		},
	}, nil, nil)
	engine, _ := newTestRouter(t, gateway)

	// Public: a rider picks a tier before booking, and the list is reference data.
	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/vehicle-types?service_type=ride", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	tiers, _ := body["vehicle_types"].([]any)
	if len(tiers) != 2 {
		t.Fatalf("vehicle_types = %v", body["vehicle_types"])
	}
	first, _ := tiers[0].(map[string]any)
	if first["key"] != "ev_bike" || first["vehicle_class"] != "BIKE" {
		t.Fatalf("first tier = %v", first)
	}
}

func TestPlaceRouteUsesPathID(t *testing.T) {
	gateway := newTestGateway(nil, &fakeDispatchClient{
		place: &dispatchpb.GetPlaceResponse{Place: &dispatchpb.Place{PlaceId: "abc123", Name: "HQ"}},
	}, nil, nil)
	engine, _ := newTestRouter(t, gateway)

	// The public route is reachable without a token and returns the place.
	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/place/abc123", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	place, _ := body["place"].(map[string]any)
	if place["place_id"] != "abc123" {
		t.Fatalf("place = %v", body["place"])
	}
}

func TestRequestDeliveryRequiresSession(t *testing.T) {
	gateway := newTestGateway(nil, &fakeDispatchClient{
		delivery: &dispatchpb.RequestDeliveryResponse{OrderId: "order-1", Status: "requested", NearbyCouriers: 2},
	}, nil, nil)
	engine, validator := newTestRouter(t, gateway)

	if recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/dispatch/delivery-requests", "", `{"parent_order_id":"order-1"}`); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", recorder.Code)
	}

	token, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/dispatch/delivery-requests", token, `{"parent_order_id":"order-1"}`)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", recorder.Code, recorder.Body.String())
	}
}

func TestDriverTasksRequiresDriverRole(t *testing.T) {
	gateway := newTestGateway(nil, &fakeDispatchClient{
		tasks: &dispatchpb.ListDriverTasksResponse{Tasks: []*dispatchpb.DriverTask{{Id: "t1", ServiceType: "ride"}}},
	}, nil, nil)
	engine, validator := newTestRouter(t, gateway)

	userToken, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	driverToken, err := validator.Generate("driver-1", []string{"driver"})
	if err != nil {
		t.Fatal(err)
	}

	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/driver/tasks", userToken); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-driver status = %d, want 403", recorder.Code)
	}
	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/driver/tasks", driverToken)
	if recorder.Code != http.StatusOK {
		t.Fatalf("driver status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	tasks, _ := body["tasks"].([]any)
	if len(tasks) != 1 {
		t.Fatalf("tasks = %v", body["tasks"])
	}
}

func TestRateTripForwardsTheBodyAndPath(t *testing.T) {
	dispatch := &fakeDispatchClient{}
	gateway := newTestGateway(nil, dispatch, nil, nil)
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("rider-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/dispatch/trips/trip-1/rating", token,
		`{"score":4,"kind":"compliment","comment":"smooth"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if dispatch.rateTrip.GetTripId() != "trip-1" || dispatch.rateTrip.GetScore() != 4 ||
		dispatch.rateTrip.GetKind() != "compliment" || dispatch.rateTrip.GetComment() != "smooth" {
		t.Fatalf("forwarded = %+v", dispatch.rateTrip)
	}
}

func TestRateTripRejectsAnOutOfRangeScore(t *testing.T) {
	dispatch := &fakeDispatchClient{}
	gateway := newTestGateway(nil, dispatch, nil, nil)
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("rider-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/dispatch/trips/trip-1/rating", token, `{"score":9}`)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (%s)", recorder.Code, recorder.Body.String())
	}
	if dispatch.rateTrip != nil {
		t.Fatal("an invalid score reached the dispatch service")
	}
}

func gatewayWithMerchant(client *fakeMerchantGatewayClient) *Gateway {
	gateway := newTestGateway(nil, nil, nil, nil)
	gateway.clients.Merchant = client
	return gateway
}

func TestPublicMerchantReadStripsContactFields(t *testing.T) {
	gateway := gatewayWithMerchant(&fakeMerchantGatewayClient{
		merchant: &merchantpb.Merchant{
			Id:                 "merchant-1",
			OwnerId:            "owner-1",
			Name:               "Test Stay Vendor",
			PhoneNumber:        "+254700000000",
			Email:              "vendor@example.test",
			Address:            "Nairobi",
			IsActive:           true,
			VerificationStatus: "approved",
		},
	})
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/merchants/merchant-1", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	merchant, _ := body["merchant"].(map[string]any)
	if merchant["name"] != "Test Stay Vendor" || merchant["address"] != "Nairobi" {
		t.Fatalf("merchant = %v", merchant)
	}
	for _, field := range []string{"owner_id", "phone_number", "email"} {
		if value, present := merchant[field]; present && value != "" {
			t.Fatalf("public merchant leaked %s = %v", field, value)
		}
	}
}

func TestMerchantCapabilityApprovalRequiresAdmin(t *testing.T) {
	merchant := &fakeMerchantGatewayClient{
		capability: &merchantpb.Capability{
			MerchantId:  "merchant-1",
			ServiceType: "estay",
			Status:      "active",
		},
	}
	gateway := gatewayWithMerchant(merchant)
	engine, validator := newTestRouter(t, gateway)

	userToken, err := validator.Generate("vendor-1", []string{"vendor", "host"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPut,
		"/api/v1/gateway/merchants/merchant-1/capabilities/estay/status",
		userToken, `{"status":"active"}`)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.updateReq != nil {
		t.Fatal("non-admin request reached merchant-service")
	}

	adminToken, err := validator.Generate("admin-1", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	recorder = doJSON(engine, http.MethodPut,
		"/api/v1/gateway/merchants/merchant-1/capabilities/estay/status",
		adminToken, `{"status":"active","reason":"standards met"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.updateReq.GetServiceType() != "estay" ||
		merchant.updateReq.GetMerchantId() != "merchant-1" ||
		merchant.updateReq.GetStatus() != "active" ||
		merchant.updateReq.GetReason() != "standards met" {
		t.Fatalf("forwarded = %+v", merchant.updateReq)
	}
}

func TestMerchantDocumentUploadForwardsOwnerRequest(t *testing.T) {
	merchant := &fakeMerchantGatewayClient{
		document: &merchantpb.Document{Id: "document-1", MerchantId: "merchant-1", Type: "id_proof"},
	}
	gateway := gatewayWithMerchant(merchant)
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("vendor-1", []string{"vendor", "host"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPost,
		"/api/v1/gateway/merchants/merchant-1/documents",
		token, `{"type":"id_proof","url":"https://files.example.test/id.pdf"}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.documentReq.GetMerchantId() != "merchant-1" ||
		merchant.documentReq.GetType() != "id_proof" ||
		merchant.documentReq.GetUrl() != "https://files.example.test/id.pdf" {
		t.Fatalf("forwarded = %+v", merchant.documentReq)
	}
}

func TestMerchantDocumentReviewRequiresAdmin(t *testing.T) {
	merchant := &fakeMerchantGatewayClient{
		document: &merchantpb.Document{Id: "document-1", MerchantId: "merchant-1", Status: "verified"},
	}
	gateway := gatewayWithMerchant(merchant)
	engine, validator := newTestRouter(t, gateway)

	userToken, err := validator.Generate("vendor-1", []string{"vendor", "host"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPost,
		"/api/v1/gateway/admin/verification/merchant-1/documents/document-1/review",
		userToken, `{"status":"verified","notes":"matches registry"}`)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.documentReviewReq != nil {
		t.Fatal("non-admin request reached merchant-service")
	}

	adminToken, err := validator.Generate("admin-1", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	recorder = doJSON(engine, http.MethodPost,
		"/api/v1/gateway/admin/verification/merchant-1/documents/document-1/review",
		adminToken, `{"status":"verified","notes":"matches registry"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.documentReviewReq.GetMerchantId() != "merchant-1" ||
		merchant.documentReviewReq.GetDocumentId() != "document-1" ||
		merchant.documentReviewReq.GetStatus() != "verified" ||
		merchant.documentReviewReq.GetNotes() != "matches registry" {
		t.Fatalf("forwarded = %+v", merchant.documentReviewReq)
	}
}

func TestMerchantVerificationQueueRequiresAdmin(t *testing.T) {
	merchant := &fakeMerchantGatewayClient{
		queue: &merchantpb.ListVerificationQueueResponse{
			Items: []*merchantpb.VerificationQueueItem{
				{Merchant: &merchantpb.Merchant{Id: "merchant-1", Name: "Vendor"}},
			},
			Total: 1,
		},
	}
	gateway := gatewayWithMerchant(merchant)
	engine, validator := newTestRouter(t, gateway)

	userToken, err := validator.Generate("vendor-1", []string{"vendor"})
	if err != nil {
		t.Fatal(err)
	}
	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/admin/verification/queue", userToken); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", recorder.Code)
	}

	adminToken, err := validator.Generate("admin-1", []string{"executive_admin"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := do(engine, http.MethodGet, "/api/v1/gateway/admin/verification/queue?status=under_review", adminToken)
	if recorder.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
}

func TestMerchantStaffInviteAndListForwardOwnerRequest(t *testing.T) {
	merchant := &fakeMerchantGatewayClient{
		staff: &merchantpb.StaffMember{
			Id:              "staff-1",
			MerchantId:      "merchant-1",
			UserId:          "member-1",
			Role:            "manager",
			Status:          "invited",
			InvitationToken: "token-1",
		},
	}
	gateway := gatewayWithMerchant(merchant)
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("owner-1", []string{"vendor", "host"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPost,
		"/api/v1/gateway/merchants/merchant-1/staff",
		token, `{"user_id":"member-1","role":"manager"}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("invite status = %d, want 201 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.inviteStaffReq.GetMerchantId() != "merchant-1" ||
		merchant.inviteStaffReq.GetUserId() != "member-1" ||
		merchant.inviteStaffReq.GetRole() != "manager" {
		t.Fatalf("forwarded invite = %+v", merchant.inviteStaffReq)
	}

	recorder = do(engine, http.MethodGet, "/api/v1/gateway/merchants/merchant-1/staff", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.listStaffReq.GetMerchantId() != "merchant-1" {
		t.Fatalf("forwarded list = %+v", merchant.listStaffReq)
	}
}

func TestMerchantStaffUpdateForwardsRoleAndStatus(t *testing.T) {
	merchant := &fakeMerchantGatewayClient{
		staff: &merchantpb.StaffMember{
			Id:         "staff-1",
			MerchantId: "merchant-1",
			UserId:     "member-1",
			Role:       "cashier",
			Status:     "active",
			IsActive:   true,
		},
	}
	gateway := gatewayWithMerchant(merchant)
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("owner-1", []string{"vendor"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPut,
		"/api/v1/gateway/merchants/merchant-1/staff/staff-1",
		token, `{"role":"cashier","status":"active"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.updateStaffReq.GetMerchantId() != "merchant-1" ||
		merchant.updateStaffReq.GetStaffId() != "staff-1" ||
		merchant.updateStaffReq.GetRole() != "cashier" ||
		merchant.updateStaffReq.GetStatus() != "active" {
		t.Fatalf("forwarded update = %+v", merchant.updateStaffReq)
	}
}

func TestMerchantStaffInvitationAcceptForwardsToken(t *testing.T) {
	merchant := &fakeMerchantGatewayClient{
		staff: &merchantpb.StaffMember{
			Id:         "staff-1",
			MerchantId: "merchant-1",
			UserId:     "member-1",
			Role:       "manager",
			Status:     "active",
			IsActive:   true,
		},
	}
	gateway := gatewayWithMerchant(merchant)
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("member-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPost,
		"/api/v1/gateway/staff/invitations/accept",
		token, `{"token":"token-1"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if merchant.acceptInviteReq.GetToken() != "token-1" {
		t.Fatalf("forwarded invite acceptance = %+v", merchant.acceptInviteReq)
	}
}
