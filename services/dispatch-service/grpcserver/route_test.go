package grpcserver

import (
	"context"
	"errors"
	"testing"

	"ehub/dispatch/services"
	dispatchpb "ehub/proto/dispatch"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type routeStub struct {
	result services.RouteResult
	err    error
	from   services.Location
	to     services.Location
}

func (s *routeStub) Route(_ context.Context, from, to services.Location) (services.RouteResult, error) {
	s.from, s.to = from, to
	return s.result, s.err
}

func TestGetRouteReturnsRoadGeometry(t *testing.T) {
	router := &routeStub{result: services.RouteResult{
		DistanceMeters:  4200,
		DurationSeconds: 600,
		Geometry:        "encoded-polyline",
	}}
	server := New(Config{Router: router})

	resp, err := server.GetRoute(context.Background(), &dispatchpb.GetRouteRequest{
		FromLat: -1.2864, FromLng: 36.8172,
		ToLat: -1.2635, ToLng: 36.8025,
	})
	if err != nil {
		t.Fatalf("GetRoute() error = %v", err)
	}
	if router.from.Latitude != -1.2864 || router.to.Longitude != 36.8025 {
		t.Fatalf("router received from=%#v to=%#v", router.from, router.to)
	}
	if resp.GetRoute().GetDistanceMeters() != 4200 ||
		resp.GetRoute().GetDurationSeconds() != 600 ||
		resp.GetRoute().GetPolyline() != "encoded-polyline" {
		t.Fatalf("route = %#v", resp.GetRoute())
	}
}

func TestGetRouteRejectsMissingCoordinates(t *testing.T) {
	server := New(Config{Router: &routeStub{}})

	_, err := server.GetRoute(context.Background(), &dispatchpb.GetRouteRequest{
		FromLat: 0, FromLng: 0, ToLat: -1.2635, ToLng: 36.8025,
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("status = %v, want InvalidArgument", status.Code(err))
	}
}

func TestGetRouteMapsRoutingErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want codes.Code
	}{
		{name: "no route", err: services.ErrNoRoute, want: codes.NotFound},
		{name: "invalid location", err: services.ErrInvalidLocation, want: codes.InvalidArgument},
		{name: "provider down", err: errors.New("connection refused"), want: codes.Unavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := New(Config{Router: &routeStub{err: tt.err}})
			_, err := server.GetRoute(context.Background(), &dispatchpb.GetRouteRequest{
				FromLat: -1.2864, FromLng: 36.8172,
				ToLat: -1.2635, ToLng: 36.8025,
			})
			if status.Code(err) != tt.want {
				t.Fatalf("status = %v, want %v", status.Code(err), tt.want)
			}
		})
	}
}

func TestGetRouteWithoutRouterIsUnavailable(t *testing.T) {
	server := New(Config{})
	_, err := server.GetRoute(context.Background(), &dispatchpb.GetRouteRequest{
		FromLat: -1.2864, FromLng: 36.8172,
		ToLat: -1.2635, ToLng: 36.8025,
	})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("status = %v, want Unavailable", status.Code(err))
	}
}
