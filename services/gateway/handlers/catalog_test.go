package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"ehub/clients"
	foodpb "ehub/proto/food"
	grocerypb "ehub/proto/grocery"

	"google.golang.org/grpc"
)

type fakeFoodClient struct {
	foodpb.FoodServiceClient
	restaurantsRequest *foodpb.ListRestaurantsRequest
	createRequest      *foodpb.CreateRestaurantRequest
}

func (f *fakeFoodClient) ListRestaurants(_ context.Context, req *foodpb.ListRestaurantsRequest, _ ...grpc.CallOption) (*foodpb.ListRestaurantsResponse, error) {
	f.restaurantsRequest = req
	return &foodpb.ListRestaurantsResponse{
		Restaurants: []*foodpb.Restaurant{{Id: "restaurant-1", Name: "Mambo Kitchen"}},
	}, nil
}

func (f *fakeFoodClient) CreateRestaurant(_ context.Context, req *foodpb.CreateRestaurantRequest, _ ...grpc.CallOption) (*foodpb.CreateRestaurantResponse, error) {
	f.createRequest = req
	return &foodpb.CreateRestaurantResponse{
		Restaurant: &foodpb.Restaurant{Id: "restaurant-2", Name: req.GetName()},
	}, nil
}

type fakeGroceryClient struct {
	grocerypb.GroceryServiceClient
	storesRequest *grocerypb.ListStoresRequest
}

func (f *fakeGroceryClient) ListStores(_ context.Context, req *grocerypb.ListStoresRequest, _ ...grpc.CallOption) (*grocerypb.ListStoresResponse, error) {
	f.storesRequest = req
	return &grocerypb.ListStoresResponse{
		Stores: []*grocerypb.Store{{Id: "store-1", Name: "Green Market"}},
	}, nil
}

func TestFoodCatalogueRoutesForwardFiltersAndUseProtoJSON(t *testing.T) {
	food := &fakeFoodClient{}
	grocery := &fakeGroceryClient{}
	gateway := New(&clients.Clients{Food: food, Grocery: grocery})
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/food/restaurants?city=Nairobi&query=Kitchen&limit=12", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("food status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	if food.restaurantsRequest.GetCity() != "Nairobi" ||
		food.restaurantsRequest.GetQuery() != "Kitchen" ||
		food.restaurantsRequest.GetLimit() != 12 {
		t.Fatalf("food filters = %+v", food.restaurantsRequest)
	}
	var foodBody map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &foodBody); err != nil {
		t.Fatalf("decode food response: %v", err)
	}
	restaurants, ok := foodBody["restaurants"].([]any)
	if !ok || len(restaurants) != 1 {
		t.Fatalf("food restaurants = %#v", foodBody["restaurants"])
	}
	restaurant, ok := restaurants[0].(map[string]any)
	if !ok || restaurant["name"] != "Mambo Kitchen" {
		t.Fatalf("food response = %#v", foodBody)
	}

	recorder = do(engine, http.MethodGet, "/api/v1/gateway/grocery/stores?city=Nairobi&limit=6", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("grocery status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	if grocery.storesRequest.GetCity() != "Nairobi" || grocery.storesRequest.GetLimit() != 6 {
		t.Fatalf("grocery filters = %+v", grocery.storesRequest)
	}
}

func TestFoodCatalogueSetupRequiresAdmin(t *testing.T) {
	food := &fakeFoodClient{}
	gateway := New(&clients.Clients{Food: food})
	engine, validator := newTestRouter(t, gateway)

	userToken, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := validator.Generate("admin-1", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"name":"Mambo Kitchen","city":"Nairobi"}`
	if recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/admin/food/restaurants", userToken, body); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", recorder.Code)
	}
	if food.createRequest != nil {
		t.Fatal("non-admin request reached food service")
	}
	if recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/admin/food/restaurants", adminToken, body); recorder.Code != http.StatusCreated {
		t.Fatalf("admin status = %d, want 201: %s", recorder.Code, recorder.Body.String())
	}
	if food.createRequest.GetName() != "Mambo Kitchen" {
		t.Fatalf("create request = %+v", food.createRequest)
	}
}
