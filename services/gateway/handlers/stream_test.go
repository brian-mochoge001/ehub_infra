package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"ehub/clients"
	"ehub/platform/auth"
	"ehub/platform/realtime"
	dispatchpb "ehub/proto/dispatch"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeStreamDispatchClient struct {
	dispatchpb.DispatchServiceClient
	trip    *dispatchpb.GetTripResponse
	err     error
	token   string
	tripID  string
	callCnt int
}

func (f *fakeStreamDispatchClient) GetTrip(ctx context.Context, req *dispatchpb.GetTripRequest, _ ...grpc.CallOption) (*dispatchpb.GetTripResponse, error) {
	f.callCnt++
	f.token = clients.SessionToken(ctx)
	f.tripID = req.GetTripId()
	return f.trip, f.err
}

type fakeStreamBroker struct {
	channel string
	events  chan []byte
	err     error
	stopped bool
}

func (b *fakeStreamBroker) Subscribe(_ context.Context, channel string) (<-chan []byte, func(), error) {
	b.channel = channel
	if b.err != nil {
		return nil, nil, b.err
	}
	if b.events == nil {
		b.events = make(chan []byte)
		close(b.events)
	}
	return b.events, func() { b.stopped = true }, nil
}

func newStreamGateway(t *testing.T, dispatch *fakeStreamDispatchClient, broker *fakeStreamBroker) (*Gateway, *gin.Engine, *auth.Validator) {
	t.Helper()
	gateway := New(&clients.Clients{Dispatch: dispatch}).WithRealtime(broker)
	engine, validator := newTestRouter(t, gateway)
	return gateway, engine, validator
}

func TestDriverStreamWritesOffersAndUsesTheDriverChannel(t *testing.T) {
	broker := &fakeStreamBroker{events: make(chan []byte, 1)}
	broker.events <- []byte(`{"type":"ride_offer","data":{"trip_id":"trip-1"}}`)
	close(broker.events)
	_, engine, validator := newStreamGateway(t, &fakeStreamDispatchClient{}, broker)

	token, err := validator.Generate("driver-1", []string{"driver"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/driver/stream", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if broker.channel != realtime.DriverChannel("driver-1") {
		t.Fatalf("channel = %q, want %q", broker.channel, realtime.DriverChannel("driver-1"))
	}
	if !broker.stopped {
		t.Fatal("stream did not stop the broker subscription")
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := recorder.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("X-Accel-Buffering = %q", got)
	}
	if !strings.Contains(recorder.Body.String(), `data: {"type":"ride_offer","data":{"trip_id":"trip-1"}}`) {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

func TestDriverStreamRequiresDriverRole(t *testing.T) {
	broker := &fakeStreamBroker{}
	_, engine, validator := newStreamGateway(t, &fakeStreamDispatchClient{}, broker)
	token, err := validator.Generate("rider-1", []string{"customer"})
	if err != nil {
		t.Fatal(err)
	}

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/driver/stream", token)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (%s)", recorder.Code, recorder.Body.String())
	}
	if broker.channel != "" {
		t.Fatalf("non-driver subscribed to %q", broker.channel)
	}
}

func TestTripStreamReturnsConflictUntilADriverIsAssigned(t *testing.T) {
	dispatch := &fakeStreamDispatchClient{
		trip: &dispatchpb.GetTripResponse{Trip: &dispatchpb.Trip{Id: "trip-1"}},
	}
	broker := &fakeStreamBroker{}
	_, engine, validator := newStreamGateway(t, dispatch, broker)
	token, err := validator.Generate("rider-1", []string{"customer"})
	if err != nil {
		t.Fatal(err)
	}

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/trips/trip-1/locations", token)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (%s)", recorder.Code, recorder.Body.String())
	}
	if dispatch.tripID != "trip-1" {
		t.Fatalf("GetTrip id = %q", dispatch.tripID)
	}
	if broker.channel != "" {
		t.Fatalf("subscribed to %q without an assigned driver", broker.channel)
	}
}

func TestTripStreamForwardsQueryTokenToDispatch(t *testing.T) {
	dispatch := &fakeStreamDispatchClient{
		trip: &dispatchpb.GetTripResponse{Trip: &dispatchpb.Trip{Id: "trip-1"}},
	}
	broker := &fakeStreamBroker{}
	_, engine, validator := newStreamGateway(t, dispatch, broker)
	token, err := validator.Generate("rider-1", []string{"customer"})
	if err != nil {
		t.Fatal(err)
	}

	target := "/api/v1/gateway/dispatch/trips/trip-1/locations?token=" + url.QueryEscape(token)
	recorder := do(engine, http.MethodGet, target, "")
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (%s)", recorder.Code, recorder.Body.String())
	}
	if dispatch.token != token {
		t.Fatalf("forwarded token = %q, want the query token", dispatch.token)
	}
}

func TestTripStreamSubscribesToTheAssignedDriversLocationChannel(t *testing.T) {
	dispatch := &fakeStreamDispatchClient{
		trip: &dispatchpb.GetTripResponse{Trip: &dispatchpb.Trip{Id: "trip-1", DriverId: "driver-1"}},
	}
	broker := &fakeStreamBroker{events: make(chan []byte, 1)}
	broker.events <- []byte(`{"type":"driver_location","data":{"latitude":-1.28,"longitude":36.81}}`)
	close(broker.events)
	_, engine, validator := newStreamGateway(t, dispatch, broker)
	token, err := validator.Generate("rider-1", []string{"customer"})
	if err != nil {
		t.Fatal(err)
	}

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/trips/trip-1/locations", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if broker.channel != realtime.DriverLocationChannel("driver-1") {
		t.Fatalf("channel = %q, want %q", broker.channel, realtime.DriverLocationChannel("driver-1"))
	}
	if !strings.Contains(recorder.Body.String(), `"type":"driver_location"`) {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

func TestTripStreamMapsDispatchNotFound(t *testing.T) {
	dispatch := &fakeStreamDispatchClient{err: status.Error(codes.NotFound, "trip not found")}
	broker := &fakeStreamBroker{}
	_, engine, validator := newStreamGateway(t, dispatch, broker)
	token, err := validator.Generate("rider-1", []string{"customer"})
	if err != nil {
		t.Fatal(err)
	}

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/trips/trip-1/locations", token)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (%s)", recorder.Code, recorder.Body.String())
	}
}

func TestStreamsAreUnavailableWithoutARealtimeBroker(t *testing.T) {
	gateway := New(&clients.Clients{Dispatch: &fakeStreamDispatchClient{}})
	engine, validator := newTestRouter(t, gateway)
	driverToken, err := validator.Generate("driver-1", []string{"driver"})
	if err != nil {
		t.Fatal(err)
	}
	riderToken, err := validator.Generate("rider-1", []string{"customer"})
	if err != nil {
		t.Fatal(err)
	}

	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/driver/stream", driverToken); recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("driver stream status = %d, want 503", recorder.Code)
	}
	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/trips/trip-1/locations", riderToken); recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("trip stream status = %d, want 503", recorder.Code)
	}
}

func TestTripStreamReturnsServiceUnavailableWhenTheBrokerFails(t *testing.T) {
	dispatch := &fakeStreamDispatchClient{
		trip: &dispatchpb.GetTripResponse{Trip: &dispatchpb.Trip{Id: "trip-1", DriverId: "driver-1"}},
	}
	broker := &fakeStreamBroker{err: errors.New("redis unavailable")}
	_, engine, validator := newStreamGateway(t, dispatch, broker)
	token, err := validator.Generate("rider-1", []string{"customer"})
	if err != nil {
		t.Fatal(err)
	}

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/dispatch/trips/trip-1/locations", token)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (%s)", recorder.Code, recorder.Body.String())
	}
}
