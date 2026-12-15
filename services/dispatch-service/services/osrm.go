package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Routing errors. The dispatch service treats a routing failure as a reason to
// fall back to its straight-line estimate, not as a reason to fail a booking:
// the rider should still be able to request a trip while the routing provider
// is unavailable.
var (
	ErrRoutingUnavailable = errors.New("routing provider is unavailable")
	ErrNoRoute            = errors.New("no route found")
)

// RouteResult is one road route between two points. DistanceMeters and
// DurationSeconds come from the routing provider, not from a straight line.
// Geometry is the provider's encoded polyline when one was requested.
type RouteResult struct {
	DistanceMeters  float64
	DurationSeconds float64
	Geometry        string
}

// Router returns the road route between two points. *OSRMClient implements it.
// Keeping this as an interface lets tests and future providers (Valhalla,
// GraphHopper) share the same callers.
type Router interface {
	Route(ctx context.Context, from, to Location) (RouteResult, error)
}

// OSRMClient is a small HTTP client for the OSRM route service. It deliberately
// uses the public route API shape instead of pulling in an SDK, so it works
// against both a self-hosted OSRM instance and the public demo server.
type OSRMClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewOSRMClient creates a route client. A nil httpClient gets a short timeout:
// routing is on the booking hot path, so it must not hold a request open.
func NewOSRMClient(baseURL string, httpClient *http.Client) *OSRMClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 3 * time.Second}
	}
	return &OSRMClient{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		httpClient: httpClient,
	}
}

// Route asks OSRM for the driving distance, duration and optional full
// geometry between from and to.
func (c *OSRMClient) Route(ctx context.Context, from, to Location) (RouteResult, error) {
	if c.baseURL == "" {
		return RouteResult{}, ErrRoutingUnavailable
	}
	if err := validateRouteLocation(from); err != nil {
		return RouteResult{}, err
	}
	if err := validateRouteLocation(to); err != nil {
		return RouteResult{}, err
	}

	coordinates := fmt.Sprintf("%s,%s;%s,%s",
		formatCoordinate(from.Longitude), formatCoordinate(from.Latitude),
		formatCoordinate(to.Longitude), formatCoordinate(to.Latitude),
	)
	requestURL := c.baseURL + "/route/v1/driving/" + coordinates +
		"?overview=full&geometries=polyline&steps=false"

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return RouteResult{}, fmt.Errorf("create OSRM route request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "ehub-dispatch/1.0")

	response, err := c.httpClient.Do(request)
	if err != nil {
		return RouteResult{}, fmt.Errorf("%w: %v", ErrRoutingUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return RouteResult{}, fmt.Errorf("%w: upstream status %d", ErrRoutingUnavailable, response.StatusCode)
	}

	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Routes  []struct {
			Distance float64 `json:"distance"`
			Duration float64 `json:"duration"`
			Geometry string  `json:"geometry"`
		} `json:"routes"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&payload); err != nil {
		return RouteResult{}, fmt.Errorf("decode OSRM response: %w", err)
	}

	switch payload.Code {
	case "Ok":
	case "NoRoute", "NoSegment":
		return RouteResult{}, ErrNoRoute
	default:
		if payload.Message != "" {
			return RouteResult{}, fmt.Errorf("%w: %s", ErrRoutingUnavailable, payload.Message)
		}
		return RouteResult{}, fmt.Errorf("%w: code %s", ErrRoutingUnavailable, payload.Code)
	}
	if len(payload.Routes) == 0 {
		return RouteResult{}, ErrNoRoute
	}
	route := payload.Routes[0]
	if route.Distance <= 0 || route.Duration <= 0 {
		return RouteResult{}, ErrNoRoute
	}
	return RouteResult{
		DistanceMeters:  route.Distance,
		DurationSeconds: route.Duration,
		Geometry:        route.Geometry,
	}, nil
}

func validateRouteLocation(location Location) error {
	if math.IsNaN(location.Latitude) || math.IsInf(location.Latitude, 0) ||
		math.IsNaN(location.Longitude) || math.IsInf(location.Longitude, 0) ||
		location.Latitude < -90 || location.Latitude > 90 ||
		location.Longitude < -180 || location.Longitude > 180 {
		return fmt.Errorf("%w: coordinates are out of range", ErrInvalidLocation)
	}
	return nil
}

func formatCoordinate(value float64) string {
	return strconv.FormatFloat(value, 'f', 6, 64)
}

var _ Router = (*OSRMClient)(nil)
