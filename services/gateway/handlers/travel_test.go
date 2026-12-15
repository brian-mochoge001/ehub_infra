package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"ehub/clients"
	travelpb "ehub/proto/travel"

	"google.golang.org/grpc"
)

type fakeTravelClient struct {
	travelpb.ScheduledTravelServiceClient
	trips      *travelpb.ListTripsResponse
	listReq    *travelpb.ListTripsRequest
	booking    *travelpb.Booking
	bookingReq *travelpb.CreateBookingRequest
	createReq  *travelpb.CreateTripRequest
}

func (f *fakeTravelClient) ListTrips(_ context.Context, req *travelpb.ListTripsRequest, _ ...grpc.CallOption) (*travelpb.ListTripsResponse, error) {
	f.listReq = req
	return f.trips, nil
}

func (f *fakeTravelClient) CreateBooking(_ context.Context, req *travelpb.CreateBookingRequest, _ ...grpc.CallOption) (*travelpb.CreateBookingResponse, error) {
	f.bookingReq = req
	return &travelpb.CreateBookingResponse{Booking: f.booking}, nil
}

func (f *fakeTravelClient) CreateTrip(_ context.Context, req *travelpb.CreateTripRequest, _ ...grpc.CallOption) (*travelpb.CreateTripResponse, error) {
	f.createReq = req
	return &travelpb.CreateTripResponse{Trip: &travelpb.Trip{Id: "trip-1", ProviderName: req.GetProviderName()}}, nil
}

func TestTravelTripSearchForwardsFixedRouteAndPassengerFilters(t *testing.T) {
	fake := &fakeTravelClient{
		trips: &travelpb.ListTripsResponse{
			Trips: []*travelpb.Trip{{Id: "trip-1", Mode: "bus", Origin: "Nairobi", Destination: "Mombasa"}},
		},
	}
	gateway := New(&clients.Clients{Travel: fake})
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodGet,
		"/api/v1/gateway/travel/trips?mode=bus&origin=Nairobi&destination=Mombasa&departure_date=2026-06-01&passenger_count=2",
		"",
	)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	if fake.listReq.GetMode() != "bus" || fake.listReq.GetOrigin() != "Nairobi" ||
		fake.listReq.GetDestination() != "Mombasa" || fake.listReq.GetPassengerCount() != 2 {
		t.Fatalf("search request = %+v", fake.listReq)
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	trips, ok := body["trips"].([]any)
	if !ok || len(trips) != 1 {
		t.Fatalf("trips = %#v", body["trips"])
	}
}

func TestTravelBookingIsAuthenticatedAndForwardsSeatSelection(t *testing.T) {
	fake := &fakeTravelClient{
		booking: &travelpb.Booking{Id: "booking-1", TripId: "trip-1", Status: "pending"},
	}
	gateway := New(&clients.Clients{Travel: fake})
	engine, validator := newTestRouter(t, gateway)
	token, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}

	recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/travel/bookings", token,
		`{"trip_id":"trip-1","seat_codes":["1A","1B"],"fare_tier_key":"economy","passenger_count":2}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", recorder.Code, recorder.Body.String())
	}
	if fake.bookingReq.GetTripId() != "trip-1" || fake.bookingReq.GetFareTierKey() != "economy" ||
		fake.bookingReq.GetPassengerCount() != 2 || len(fake.bookingReq.GetSeatCodes()) != 2 {
		t.Fatalf("booking request = %+v", fake.bookingReq)
	}
}

func TestTravelTripSetupRequiresAdmin(t *testing.T) {
	fake := &fakeTravelClient{}
	gateway := New(&clients.Clients{Travel: fake})
	engine, validator := newTestRouter(t, gateway)
	userToken, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := validator.Generate("admin-1", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"mode":"bus","provider_id":"provider-1","provider_name":"Example","origin":"Nairobi","destination":"Mombasa"}`

	if recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/admin/travel/trips", userToken, body); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", recorder.Code)
	}
	if recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/admin/travel/trips", adminToken, body); recorder.Code != http.StatusCreated {
		t.Fatalf("admin status = %d, want 201: %s", recorder.Code, recorder.Body.String())
	}
	if fake.createReq.GetProviderId() != "provider-1" {
		t.Fatalf("create request = %+v", fake.createReq)
	}
}
