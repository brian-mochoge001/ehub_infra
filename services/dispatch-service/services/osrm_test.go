package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOSRMClientRoute(t *testing.T) {
	var requestPath, overview, geometries string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestPath = request.URL.Path
		overview = request.URL.Query().Get("overview")
		geometries = request.URL.Query().Get("geometries")
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{
			"code": "Ok",
			"routes": [{
				"distance": 4820.5,
				"duration": 612.0,
				"geometry": "encoded-polyline"
			}]
		}`))
	}))
	defer server.Close()

	client := NewOSRMClient(server.URL, server.Client())
	route, err := client.Route(context.Background(),
		Location{Latitude: -1.2864, Longitude: 36.8172},
		Location{Latitude: -1.2634, Longitude: 36.8025},
	)
	if err != nil {
		t.Fatal(err)
	}
	if route.DistanceMeters != 4820.5 || route.DurationSeconds != 612 || route.Geometry != "encoded-polyline" {
		t.Fatalf("route = %#v", route)
	}
	wantPath := "/route/v1/driving/36.817200,-1.286400;36.802500,-1.263400"
	if requestPath != wantPath {
		t.Fatalf("path = %q, want %q", requestPath, wantPath)
	}
	if overview != "full" || geometries != "polyline" {
		t.Fatalf("overview/geometries = %q/%q", overview, geometries)
	}
}

func TestOSRMClientNoRoute(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{"code":"NoRoute","message":"Impossible route"}`))
	}))
	defer server.Close()

	client := NewOSRMClient(server.URL, server.Client())
	_, err := client.Route(context.Background(), Location{Latitude: 0, Longitude: 0}, Location{Latitude: 1, Longitude: 1})
	if !errors.Is(err, ErrNoRoute) {
		t.Fatalf("error = %v, want no route", err)
	}
}

func TestOSRMClientUpstreamFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "unavailable", http.StatusBadGateway)
	}))
	defer server.Close()

	client := NewOSRMClient(server.URL, server.Client())
	_, err := client.Route(context.Background(), Location{Latitude: 0, Longitude: 0}, Location{Latitude: 1, Longitude: 1})
	if !errors.Is(err, ErrRoutingUnavailable) {
		t.Fatalf("error = %v, want routing unavailable", err)
	}
}

func TestOSRMClientRejectsInvalidCoordinatesBeforeRequest(t *testing.T) {
	requested := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requested = true
	}))
	defer server.Close()

	client := NewOSRMClient(server.URL, server.Client())
	_, err := client.Route(context.Background(), Location{Latitude: 91, Longitude: 0}, Location{Latitude: 0, Longitude: 0})
	if !errors.Is(err, ErrInvalidLocation) {
		t.Fatalf("error = %v, want invalid location", err)
	}
	if requested {
		t.Fatal("invalid coordinates should not reach OSRM")
	}
}

func TestRouteLegFallsBackWhenRouterFails(t *testing.T) {
	from := Location{Latitude: 0, Longitude: 0}
	to := Location{Latitude: 0.045, Longitude: 0}
	distanceKm, durationMinutes, polyline := routeLeg(context.Background(), failingRouter{}, from, to, 30)
	if distanceKm < 4.9 || distanceKm > 5.1 {
		t.Fatalf("distance = %.3f, want about 5", distanceKm)
	}
	if durationMinutes < 9.9 || durationMinutes > 10.1 {
		t.Fatalf("duration = %.2f, want about 10", durationMinutes)
	}
	if polyline != "" {
		t.Fatalf("polyline = %q, want empty fallback", polyline)
	}
}

func TestRouteLegUsesRoadDistanceAndPolyline(t *testing.T) {
	router := staticRouter{route: RouteResult{DistanceMeters: 6400, DurationSeconds: 900, Geometry: "line"}}
	distanceKm, durationMinutes, polyline := routeLeg(context.Background(), router,
		Location{Latitude: 0, Longitude: 0}, Location{Latitude: 0.045, Longitude: 0}, 30)
	if distanceKm != 6.4 || durationMinutes != 15 || polyline != "line" {
		t.Fatalf("leg = %.2f km / %.2f min / %q", distanceKm, durationMinutes, polyline)
	}
}

type staticRouter struct {
	route RouteResult
	err   error
}

func (s staticRouter) Route(context.Context, Location, Location) (RouteResult, error) {
	return s.route, s.err
}

type failingRouter struct{}

func (failingRouter) Route(context.Context, Location, Location) (RouteResult, error) {
	return RouteResult{}, ErrRoutingUnavailable
}
