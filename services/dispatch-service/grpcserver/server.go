// Package grpcserver exposes the dispatch-service over gRPC. It delegates to
// the same service layer used by the HTTP handlers.
package grpcserver

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"ehub/dispatch/db"
	"ehub/dispatch/services"
	"ehub/platform/auth"
	dispatchpb "ehub/proto/dispatch"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// authenticatedDriverID returns the caller's driver id from the request context
// and requires the driver role. A driver_id supplied in the payload must match.
func authenticatedDriverID(ctx context.Context, requested string) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "missing authenticated driver")
	}
	if requested != "" && requested != userID {
		return "", status.Error(codes.PermissionDenied, "cannot act on behalf of another driver")
	}
	if !auth.HasRole(ctx, "driver") {
		return "", status.Error(codes.PermissionDenied, "driver role required")
	}
	return userID, nil
}

// DriverStatusUpdater is satisfied by db.DriverRepository.
type DriverStatusUpdater interface {
	SetDriverStatus(ctx context.Context, userID, status string) error
}

// PlacesSearcher is satisfied by services.GooglePlacesClient.
type PlacesSearcher interface {
	Autocomplete(ctx context.Context, query string, bias *services.Location, sessionToken string) ([]services.PlaceSuggestion, error)
	GetPlace(ctx context.Context, placeID, sessionToken string) (services.PlaceDetails, error)
}

// NearbyBusinessSearcher is satisfied by db.BusinessRepository.
type NearbyBusinessSearcher interface {
	NearbyBusinesses(ctx context.Context, latitude, longitude, radiusMeters float64, serviceType string, limit int) ([]db.NearbyBusiness, error)
}

// DeliveryLifecycle is satisfied by services.DeliveryService.
type DeliveryLifecycle interface {
	Publish(ctx context.Context, customerID string, request services.PublishRequest) (services.PublishResult, error)
	PublishLiquorOrder(ctx context.Context, customerID string, input services.LiquorOrderRequest, request services.PublishRequest) (services.PublishResult, error)
	PublishFoodOrder(ctx context.Context, customerID string, input services.FoodOrderRequest, request services.PublishRequest) (services.PublishResult, error)
	ListRequests(ctx context.Context, driverUserID string, limit int) ([]services.Delivery, error)
	Accept(ctx context.Context, driverUserID, deliveryID string) (services.Delivery, error)
	Decline(ctx context.Context, driverUserID, deliveryID, reason string) error
	PickUp(ctx context.Context, driverUserID, deliveryID, photoURL, notes string) (services.Delivery, error)
	Deliver(ctx context.Context, driverUserID, deliveryID string, completion services.DeliveryCompletion) (services.Delivery, error)
	Release(ctx context.Context, callerID, deliveryID string) (services.Delivery, error)
	RejectPickupProof(ctx context.Context, callerID, deliveryID, reason string) (services.Delivery, error)
	Confirm(ctx context.Context, customerID, deliveryID string) (services.Delivery, error)
	MarkReady(ctx context.Context, callerID, deliveryID string) (services.Delivery, error)
	Cancel(ctx context.Context, callerID, deliveryID string) (services.Delivery, error)
	Get(ctx context.Context, callerID, deliveryID string) (services.Delivery, error)
	ListHistory(ctx context.Context, driverUserID string, limit int) ([]services.Delivery, error)
	ListOrderDeliveries(ctx context.Context, customerID, parentOrderID string) ([]services.Delivery, error)
	ListMerchantDeliveries(ctx context.Context, callerID string, statuses []string, businessID string, limit int) ([]services.Delivery, error)
}

// ActiveTaskReader is satisfied by db.DriverRepository.
type ActiveTaskReader interface {
	ActiveTasks(ctx context.Context, userID string) ([]db.DriverTask, error)
}

// VehicleCatalogue is satisfied by services.VehicleCatalogue.
type VehicleCatalogue interface {
	List(ctx context.Context, service string) ([]services.VehicleType, error)
}

// RideLifecycle is satisfied by services.RideService.
type RideLifecycle interface {
	CreateTrip(ctx context.Context, userID string, ride services.NewRide) (services.Trip, error)
	ListRideRequests(ctx context.Context, driverUserID string, limit int) ([]services.Trip, error)
	AcceptTrip(ctx context.Context, driverUserID, tripID string) (services.Trip, error)
	DeclineTrip(ctx context.Context, driverUserID, tripID, reason string) error
	StartTrip(ctx context.Context, driverUserID, tripID string) (services.Trip, error)
	CompleteTrip(ctx context.Context, driverUserID, tripID string) (services.Trip, error)
	CancelTrip(ctx context.Context, callerID, tripID, reason string) (services.Trip, error)
	GetTrip(ctx context.Context, callerID, tripID string) (services.Trip, error)
	ListRideHistory(ctx context.Context, userID string, limit int) ([]services.Trip, error)
}

// ServiceRatings is satisfied by services.RatingService.
type ServiceRatings interface {
	RateTrip(ctx context.Context, authorUserID, tripID string, rating services.NewRating) (services.Rating, services.RatingSummary, error)
	RateDelivery(ctx context.Context, authorUserID, deliveryID string, rating services.NewRating) (services.Rating, services.RatingSummary, error)
	ListTripRatings(ctx context.Context, callerID, tripID string) ([]services.Rating, error)
	ListDeliveryRatings(ctx context.Context, callerID, deliveryID string) ([]services.Rating, error)
	RatingSummary(ctx context.Context, subjectUserID, subjectRole string) (services.RatingSummary, error)
}

// Config carries the collaborators the dispatch gRPC server delegates to.
type Config struct {
	Finder       *services.Finder
	Locations    services.LocationUpdater
	DriverStatus DriverStatusUpdater
	Places       PlacesSearcher
	Businesses   NearbyBusinessSearcher
	Deliveries   DeliveryLifecycle
	Tasks        ActiveTaskReader
	Rides        RideLifecycle
	Vehicles     VehicleCatalogue
	Ratings      ServiceRatings
	Router       services.Router
	Surge        services.SurgeIndex
}

type Server struct {
	dispatchpb.UnimplementedDispatchServiceServer
	finder       *services.Finder
	locations    services.LocationUpdater
	driverStatus DriverStatusUpdater
	places       PlacesSearcher
	businesses   NearbyBusinessSearcher
	deliveries   DeliveryLifecycle
	tasks        ActiveTaskReader
	rides        RideLifecycle
	vehicles     VehicleCatalogue
	ratings      ServiceRatings
	router       services.Router
	surge        services.SurgeIndex
}

func New(cfg Config) *Server {
	return &Server{
		finder:       cfg.Finder,
		locations:    cfg.Locations,
		driverStatus: cfg.DriverStatus,
		places:       cfg.Places,
		businesses:   cfg.Businesses,
		deliveries:   cfg.Deliveries,
		tasks:        cfg.Tasks,
		rides:        cfg.Rides,
		vehicles:     cfg.Vehicles,
		ratings:      cfg.Ratings,
		router:       cfg.Router,
		surge:        cfg.Surge,
	}
}

func (s *Server) FindDriver(ctx context.Context, req *dispatchpb.FindDriverRequest) (*dispatchpb.FindDriverResponse, error) {
	match, err := s.finder.FindDriver(ctx, services.Location{
		Latitude:  req.GetLat(),
		Longitude: req.GetLng(),
	}, req.GetServiceType(), req.GetVehicleType())
	if err != nil {
		return nil, driverSearchError(err)
	}
	resp := &dispatchpb.FindDriverResponse{}
	if match.DriverID != "" {
		resp.Driver = toDriverMatch(match)
	}
	return resp, nil
}

func (s *Server) NearbyDrivers(ctx context.Context, req *dispatchpb.NearbyDriversRequest) (*dispatchpb.NearbyDriversResponse, error) {
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	matches, err := s.finder.NearbyDrivers(ctx, services.Location{
		Latitude:  req.GetLat(),
		Longitude: req.GetLng(),
	}, req.GetServiceType(), req.GetVehicleType(), limit)
	if err != nil {
		return nil, driverSearchError(err)
	}
	drivers := make([]*dispatchpb.DriverMatch, 0, len(matches))
	for _, match := range matches {
		drivers = append(drivers, toDriverMatch(match))
	}
	return &dispatchpb.NearbyDriversResponse{Drivers: drivers}, nil
}

// ListVehicleTypes returns the bookable tiers the client renders.
func (s *Server) ListVehicleTypes(ctx context.Context, req *dispatchpb.ListVehicleTypesRequest) (*dispatchpb.ListVehicleTypesResponse, error) {
	vehicles, err := s.vehicles.List(ctx, req.GetServiceType())
	if err != nil {
		return nil, status.Error(codes.Internal, "vehicle types are temporarily unavailable")
	}
	out := make([]*dispatchpb.VehicleType, 0, len(vehicles))
	for _, vehicle := range vehicles {
		out = append(out, toVehicleType(vehicle))
	}
	return &dispatchpb.ListVehicleTypesResponse{VehicleTypes: out}, nil
}

// driverSearchError separates a bad request from an unavailable search.
func driverSearchError(err error) error {
	if errors.Is(err, services.ErrInvalidLocation) || errors.Is(err, services.ErrUnknownVehicleType) {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	return status.Error(codes.Internal, "driver search is temporarily unavailable")
}

// surgeFor resolves the live zone multiplier for an estimate. A missing pickup
// keeps the deterministic time-of-day peak only; a provider outage fails open,
// while malformed coordinates are a caller error.
func (s *Server) surgeFor(ctx context.Context, lat, lng float64) (float64, error) {
	if s.surge == nil || (lat == 0 && lng == 0) {
		return 1, nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	multiplier, err := s.surge.Multiplier(lookupCtx, services.Location{Latitude: lat, Longitude: lng})
	if err != nil {
		if errors.Is(err, services.ErrInvalidLocation) {
			return 1, status.Error(codes.InvalidArgument, err.Error())
		}
		return 1, nil
	}
	if multiplier < 1 {
		return 1, nil
	}
	if multiplier > services.MaxSurgeMultiplier {
		return services.MaxSurgeMultiplier, nil
	}
	return multiplier, nil
}

func (s *Server) EstimateFare(ctx context.Context, req *dispatchpb.EstimateFareRequest) (*dispatchpb.EstimateFareResponse, error) {
	if req.GetDistanceKm() <= 0 || req.GetDurationMinutes() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "distance_km and duration_minutes must be greater than zero")
	}

	weather := services.WeatherCondition(req.GetWeather())
	if weather == "" {
		weather = services.WeatherClear
	}
	traffic := services.TrafficCondition(req.GetTraffic())
	if traffic == "" {
		traffic = services.TrafficFreeFlow
	}
	currentFuel, baselineFuel := services.ResolveFuelPrices(req.GetCurrentFuelPrice(), req.GetBaselineFuelPrice())
	minFare := req.GetMinFare()
	if minFare <= 0 {
		minFare = 50.0 // the Economy base fare, in KES
	}
	surge, err := s.surgeFor(ctx, req.GetPickupLat(), req.GetPickupLng())
	if err != nil {
		return nil, err
	}

	if key := strings.TrimSpace(req.GetVehicleTierKey()); key != "" {
		tier, breakdown, err := services.EstimateRideFare(services.RideFareRequest{
			TierKey:           key,
			DistanceKm:        req.GetDistanceKm(),
			DurationMinutes:   req.GetDurationMinutes(),
			Weather:           weather,
			Traffic:           traffic,
			CurrentFuelPrice:  currentFuel,
			BaselineFuelPrice: baselineFuel,
			MinFare:           minFare,
			SurgeMultiplier:   surge,
		})
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid vehicle tier key")
		}
		return &dispatchpb.EstimateFareResponse{
			Estimate: &dispatchpb.FareEstimate{
				Tier:      tier.Name,
				Seats:     int32(tier.Seats),
				Breakdown: toFareBreakdown(breakdown),
			},
		}, nil
	}

	estimates := make(map[string]*dispatchpb.FareEstimate, len(services.RideTierOrder))
	for _, key := range services.RideTierOrder {
		tier, breakdown, err := services.EstimateRideFare(services.RideFareRequest{
			TierKey:           key,
			DistanceKm:        req.GetDistanceKm(),
			DurationMinutes:   req.GetDurationMinutes(),
			Weather:           weather,
			Traffic:           traffic,
			CurrentFuelPrice:  currentFuel,
			BaselineFuelPrice: baselineFuel,
			MinFare:           minFare,
			SurgeMultiplier:   surge,
		})
		if err != nil {
			return nil, status.Error(codes.Internal, "fare estimate failed")
		}
		estimates[key] = &dispatchpb.FareEstimate{
			Tier:      tier.Name,
			Seats:     int32(tier.Seats),
			Breakdown: toFareBreakdown(breakdown),
		}
	}
	return &dispatchpb.EstimateFareResponse{Estimates: estimates}, nil
}

// GetRoute exposes the same OSRM router used to price a ride. It is public:
// clients need the geometry before they have a session (destination preview)
// and again while a driver is navigating an active task.
func (s *Server) GetRoute(ctx context.Context, req *dispatchpb.GetRouteRequest) (*dispatchpb.GetRouteResponse, error) {
	if s.router == nil {
		return nil, status.Error(codes.Unavailable, "routing provider is unavailable")
	}
	from := services.Location{Latitude: req.GetFromLat(), Longitude: req.GetFromLng()}
	to := services.Location{Latitude: req.GetToLat(), Longitude: req.GetToLng()}
	if (from.Latitude == 0 && from.Longitude == 0) || (to.Latitude == 0 && to.Longitude == 0) {
		return nil, status.Error(codes.InvalidArgument, "from and to coordinates are required")
	}
	route, err := s.router.Route(ctx, from, to)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrInvalidLocation):
			return nil, status.Error(codes.InvalidArgument, "route coordinates are out of range")
		case errors.Is(err, services.ErrNoRoute):
			return nil, status.Error(codes.NotFound, "no route found")
		default:
			return nil, status.Error(codes.Unavailable, "routing provider is unavailable")
		}
	}
	return &dispatchpb.GetRouteResponse{
		Route: &dispatchpb.Route{
			DistanceMeters:  route.DistanceMeters,
			DurationSeconds: route.DurationSeconds,
			Polyline:        route.Geometry,
		},
	}, nil
}

func (s *Server) UpdateDriverLocation(ctx context.Context, req *dispatchpb.UpdateDriverLocationRequest) (*dispatchpb.UpdateDriverLocationResponse, error) {
	driverID, err := authenticatedDriverID(ctx, req.GetDriverId())
	if err != nil {
		return nil, err
	}
	location := services.Location{Latitude: req.GetLat(), Longitude: req.GetLng()}
	if _, err := services.H3CellForLocation(location); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := s.locations.UpdateDriverLocation(ctx, driverID, location); err != nil {
		return nil, status.Error(codes.Unavailable, "could not update driver location")
	}
	return &dispatchpb.UpdateDriverLocationResponse{Status: "indexed"}, nil
}

func (s *Server) SetDriverAvailability(ctx context.Context, req *dispatchpb.SetDriverAvailabilityRequest) (*dispatchpb.SetDriverAvailabilityResponse, error) {
	driverID, err := authenticatedDriverID(ctx, req.GetDriverId())
	if err != nil {
		return nil, err
	}
	statusValue := strings.ToLower(strings.TrimSpace(req.GetStatus()))
	if statusValue != "online" && statusValue != "offline" {
		return nil, status.Error(codes.InvalidArgument, "status must be online or offline")
	}
	if err := s.driverStatus.SetDriverStatus(ctx, driverID, statusValue); err != nil {
		if errors.Is(err, db.ErrDriverNotFound) {
			return nil, status.Error(codes.NotFound, "driver profile not found")
		}
		return nil, status.Error(codes.Unavailable, "could not update driver availability")
	}
	return &dispatchpb.SetDriverAvailabilityResponse{Status: statusValue}, nil
}

func toDriverMatch(match services.DriverMatch) *dispatchpb.DriverMatch {
	return &dispatchpb.DriverMatch{
		DriverId:       match.DriverID,
		EtaMinutes:     match.ETAMinutes,
		DistanceMeters: match.DistanceMeters,
		Latitude:       match.Latitude,
		Longitude:      match.Longitude,
	}
}

func toFareBreakdown(b services.FareBreakdown) *dispatchpb.FareBreakdown {
	return &dispatchpb.FareBreakdown{
		BaseFare:         b.BaseFare,
		DistanceCost:     b.DistanceCost,
		TimeCost:         b.TimeCost,
		RoadAdjustment:   b.RoadAdjustment,
		TrafficSurcharge: b.TrafficSurcharge,
		WeatherSurcharge: b.WeatherSurcharge,
		FuelSurcharge:    b.FuelSurcharge,
		PeakSurcharge:    b.PeakSurcharge,
		SurgeMultiplier:  b.SurgeMultiplier,
		SurgeSurcharge:   b.SurgeSurcharge,
		Subtotal:         b.Subtotal,
		TotalFare:        b.TotalFare,
		Currency:         b.Currency,
	}
}

// AutocompletePlaces proxies a place autocomplete query to the places provider.
// A query shorter than three characters returns an empty result set, mirroring
// the HTTP handler.
func (s *Server) AutocompletePlaces(ctx context.Context, req *dispatchpb.AutocompletePlacesRequest) (*dispatchpb.AutocompletePlacesResponse, error) {
	query := strings.TrimSpace(req.GetQuery())
	if len([]rune(query)) < 3 {
		return &dispatchpb.AutocompletePlacesResponse{}, nil
	}
	var bias *services.Location
	if req.GetLat() != 0 || req.GetLng() != 0 {
		if req.GetLat() == 0 || req.GetLng() == 0 {
			return nil, status.Error(codes.InvalidArgument, "lat and lng must be provided together")
		}
		bias = &services.Location{Latitude: req.GetLat(), Longitude: req.GetLng()}
	}
	suggestions, err := s.places.Autocomplete(ctx, query, bias, req.GetSessionToken())
	if err != nil {
		if errors.Is(err, services.ErrPlacesUnavailable) {
			return nil, status.Error(codes.Unavailable, "places search is temporarily unavailable")
		}
		if errors.Is(err, services.ErrInvalidBias) || errors.Is(err, services.ErrQueryTooShort) {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, status.Error(codes.Unavailable, "places search failed")
	}
	out := make([]*dispatchpb.PlaceSuggestion, 0, len(suggestions))
	for _, suggestion := range suggestions {
		out = append(out, &dispatchpb.PlaceSuggestion{
			PlaceId:       suggestion.PlaceID,
			Description:   suggestion.Description,
			MainText:      suggestion.MainText,
			SecondaryText: suggestion.SecondaryText,
		})
	}
	return &dispatchpb.AutocompletePlacesResponse{Suggestions: out}, nil
}

// GetPlace returns details for a single place id.
func (s *Server) GetPlace(ctx context.Context, req *dispatchpb.GetPlaceRequest) (*dispatchpb.GetPlaceResponse, error) {
	place, err := s.places.GetPlace(ctx, req.GetPlaceId(), req.GetSessionToken())
	if err != nil {
		if errors.Is(err, services.ErrPlaceNotFound) {
			return nil, status.Error(codes.NotFound, "place not found")
		}
		return nil, status.Error(codes.Unavailable, "place details are temporarily unavailable")
	}
	return &dispatchpb.GetPlaceResponse{Place: &dispatchpb.Place{
		PlaceId:          place.PlaceID,
		Name:             place.Name,
		FormattedAddress: place.FormattedAddress,
		Latitude:         place.Latitude,
		Longitude:        place.Longitude,
	}}, nil
}

// NearbyBusinesses lists active businesses of a miniservice type near a point.
func (s *Server) NearbyBusinesses(ctx context.Context, req *dispatchpb.NearbyBusinessesRequest) (*dispatchpb.NearbyBusinessesResponse, error) {
	if req.GetLat() == 0 || req.GetLng() == 0 {
		return nil, status.Error(codes.InvalidArgument, "lat and lng are required")
	}
	serviceType := strings.ToLower(strings.TrimSpace(req.GetServiceType()))
	if serviceType != "grocery" && serviceType != "liquor" {
		return nil, status.Error(codes.InvalidArgument, "service_type must be grocery or liquor")
	}
	radius := req.GetRadiusMeters()
	if radius <= 0 {
		radius = 5000
	}
	if radius > 50000 {
		radius = 50000
	}
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	businesses, err := s.businesses.NearbyBusinesses(ctx, req.GetLat(), req.GetLng(), radius, serviceType, limit)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "nearby business search is temporarily unavailable")
	}
	out := make([]*dispatchpb.NearbyBusiness, 0, len(businesses))
	for _, business := range businesses {
		out = append(out, &dispatchpb.NearbyBusiness{
			Id:              business.ID,
			Name:            business.Name,
			Description:     derefString(business.Description),
			LogoUrl:         derefString(business.LogoURL),
			BannerUrl:       derefString(business.BannerURL),
			PhoneNumber:     derefString(business.PhoneNumber),
			MiniserviceType: business.Miniservice,
			Rating:          business.Rating,
			ReviewCount:     business.ReviewCount,
			City:            derefString(business.City),
			Latitude:        business.Latitude,
			Longitude:       business.Longitude,
			DistanceMeters:  business.DistanceM,
		})
	}
	return &dispatchpb.NearbyBusinessesResponse{Businesses: out}, nil
}

// RequestDelivery publishes delivery requests for the caller's pending order
// children. The user identity comes from the session token.
func (s *Server) RequestDelivery(ctx context.Context, req *dispatchpb.RequestDeliveryRequest) (*dispatchpb.RequestDeliveryResponse, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing authenticated user")
	}
	parentOrderID := strings.TrimSpace(req.GetParentOrderId())
	if parentOrderID == "" {
		return nil, status.Error(codes.InvalidArgument, "parent_order_id is required")
	}
	publishRequest := services.PublishRequest{
		ParentOrderID:  parentOrderID,
		VehicleTypeKey: req.GetVehicleType(),
		WeightKg:       req.GetCargoWeightKg(),
	}
	var result services.PublishResult
	var err error
	if liquor := req.GetLiquorOrder(); liquor != nil {
		if liquor.GetOrderId() != parentOrderID {
			return nil, status.Error(codes.InvalidArgument, "liquor order id must match parent_order_id")
		}
		result, err = s.deliveries.PublishLiquorOrder(ctx, userID, services.LiquorOrderRequest{
			OrderID:       liquor.GetOrderId(),
			MerchantID:    liquor.GetMerchantId(),
			MerchantName:  liquor.GetMerchantName(),
			RecipientName: liquor.GetRecipientName(),
			TotalAmount:   strconv.FormatFloat(liquor.GetTotalAmount(), 'f', 2, 64),
			Currency:      liquor.GetCurrency(),
			Pickup: services.Location{
				Latitude:  liquor.GetPickupLatitude(),
				Longitude: liquor.GetPickupLongitude(),
			},
			Dropoff: services.Location{
				Latitude:  liquor.GetDropoffLatitude(),
				Longitude: liquor.GetDropoffLongitude(),
			},
			WeightKg: req.GetCargoWeightKg(),
		}, publishRequest)
	} else if food := req.GetFoodOrder(); food != nil {
		if food.GetOrderId() != parentOrderID {
			return nil, status.Error(codes.InvalidArgument, "food order id must match parent_order_id")
		}
		result, err = s.deliveries.PublishFoodOrder(ctx, userID, services.FoodOrderRequest{
			OrderID: food.GetOrderId(), MerchantID: food.GetMerchantId(),
			MerchantName: food.GetMerchantName(),
			TotalAmount:  strconv.FormatFloat(food.GetTotalAmount(), 'f', 2, 64),
			Currency:     food.GetCurrency(),
			Pickup: services.Location{
				Latitude: food.GetPickupLatitude(), Longitude: food.GetPickupLongitude(),
			},
			Dropoff: services.Location{
				Latitude: food.GetDropoffLatitude(), Longitude: food.GetDropoffLongitude(),
			},
			WeightKg: req.GetCargoWeightKg(),
		}, publishRequest)
	} else {
		result, err = s.deliveries.Publish(ctx, userID, publishRequest)
	}
	if err != nil {
		return nil, deliveryError(err)
	}
	response := &dispatchpb.RequestDeliveryResponse{
		OrderId:           result.ParentOrderID,
		Status:            result.Status,
		CourierEtaMinutes: result.CourierETA,
		NearbyCouriers:    int32(result.NearbyCouriers),
		VehicleType:       result.VehicleType,
		VehicleClass:      result.VehicleClass,
		CargoCapacityKg:   result.CargoCapacityKg,
	}
	for _, delivery := range result.Deliveries {
		response.Deliveries = append(response.Deliveries, toDelivery(delivery))
	}
	return response, nil
}

// ListDeliveryRequests returns open deliveries near the authenticated courier.
func (s *Server) ListDeliveryRequests(ctx context.Context, req *dispatchpb.ListDeliveryRequestsRequest) (*dispatchpb.ListDeliveryRequestsResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	requests, err := s.deliveries.ListRequests(ctx, driverID, int(req.GetLimit()))
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.ListDeliveryRequestsResponse{Deliveries: toDeliveries(requests)}, nil
}

// AcceptDelivery reserves the authenticated courier for a requested delivery.
func (s *Server) AcceptDelivery(ctx context.Context, req *dispatchpb.AcceptDeliveryRequest) (*dispatchpb.AcceptDeliveryResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.Accept(ctx, driverID, req.GetDeliveryId())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.AcceptDeliveryResponse{Delivery: toDelivery(delivery)}, nil
}

// DeclineDelivery records that the courier passed on an offer. The delivery
// stays open to other couriers and is hidden from this courier's feed.
func (s *Server) DeclineDelivery(ctx context.Context, req *dispatchpb.DeclineDeliveryRequest) (*dispatchpb.DeclineDeliveryResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	if err := s.deliveries.Decline(ctx, driverID, req.GetDeliveryId(), req.GetReason()); err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.DeclineDeliveryResponse{}, nil
}

// PickUpDelivery records the courier's collection and its required pickup
// photo. It only moves the delivery to picked_up; a cashier must verify the
// photo and release it before it is out for delivery.
func (s *Server) PickUpDelivery(ctx context.Context, req *dispatchpb.PickUpDeliveryRequest) (*dispatchpb.PickUpDeliveryResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.PickUp(ctx, driverID, req.GetDeliveryId(), req.GetPhotoUrl(), req.GetNotes())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.PickUpDeliveryResponse{Delivery: toDelivery(delivery)}, nil
}

// CompleteDelivery records the courier's dropoff photo and soft-completes the
// delivery. The customer still confirms receipt.
func (s *Server) CompleteDelivery(ctx context.Context, req *dispatchpb.CompleteDeliveryRequest) (*dispatchpb.CompleteDeliveryResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.Deliver(ctx, driverID, req.GetDeliveryId(), services.DeliveryCompletion{
		PhotoURL:            req.GetPhotoUrl(),
		Notes:               req.GetNotes(),
		RecipientIDPhotoURL: req.GetRecipientIdPhotoUrl(),
		RecipientName:       req.GetRecipientName(),
	})
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.CompleteDeliveryResponse{Delivery: toDelivery(delivery)}, nil
}

// ReleaseDelivery is the merchant cashier verifying the pickup photo and
// marking the order out for delivery.
func (s *Server) ReleaseDelivery(ctx context.Context, req *dispatchpb.ReleaseDeliveryRequest) (*dispatchpb.ReleaseDeliveryResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.Release(ctx, userID, req.GetDeliveryId())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.ReleaseDeliveryResponse{Delivery: toDelivery(delivery)}, nil
}

// RejectDeliveryProof rejects the courier's pickup photo; the courier can retake
// it while the delivery stays picked_up.
func (s *Server) RejectDeliveryProof(ctx context.Context, req *dispatchpb.RejectDeliveryProofRequest) (*dispatchpb.RejectDeliveryProofResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.RejectPickupProof(ctx, userID, req.GetDeliveryId(), req.GetReason())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.RejectDeliveryProofResponse{Delivery: toDelivery(delivery)}, nil
}

// ConfirmDelivery is the customer confirming receipt. Only the delivery's
// customer may call it.
func (s *Server) ConfirmDelivery(ctx context.Context, req *dispatchpb.ConfirmDeliveryRequest) (*dispatchpb.ConfirmDeliveryResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.Confirm(ctx, userID, req.GetDeliveryId())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.ConfirmDeliveryResponse{Delivery: toDelivery(delivery)}, nil
}

// CancelDelivery withdraws a delivery that has not been picked up. Either the
// customer or the assigned courier may cancel.
func (s *Server) CancelDelivery(ctx context.Context, req *dispatchpb.CancelDeliveryRequest) (*dispatchpb.CancelDeliveryResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.Cancel(ctx, userID, req.GetDeliveryId())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.CancelDeliveryResponse{Delivery: toDelivery(delivery)}, nil
}

// GetDelivery returns a delivery the caller is party to.
func (s *Server) GetDelivery(ctx context.Context, req *dispatchpb.GetDeliveryRequest) (*dispatchpb.GetDeliveryResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.Get(ctx, userID, req.GetDeliveryId())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.GetDeliveryResponse{Delivery: toDelivery(delivery)}, nil
}

// ListDeliveryHistory returns the caller's finished deliveries.
func (s *Server) ListDeliveryHistory(ctx context.Context, req *dispatchpb.ListDeliveryHistoryRequest) (*dispatchpb.ListDeliveryHistoryResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	history, err := s.deliveries.ListHistory(ctx, driverID, int(req.GetLimit()))
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.ListDeliveryHistoryResponse{Deliveries: toDeliveries(history)}, nil
}

// ListOrderDeliveries returns the customer's deliveries for one checkout group.
func (s *Server) ListOrderDeliveries(ctx context.Context, req *dispatchpb.ListOrderDeliveriesRequest) (*dispatchpb.ListOrderDeliveriesResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.GetParentOrderId()) == "" {
		return nil, status.Error(codes.InvalidArgument, "parent_order_id is required")
	}
	deliveries, err := s.deliveries.ListOrderDeliveries(ctx, userID, req.GetParentOrderId())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.ListOrderDeliveriesResponse{Deliveries: toDeliveries(deliveries)}, nil
}

// ListMerchantDeliveries returns the cashier/owner queue for every business the
// caller manages: owned businesses plus those where they are an active
// manager/cashier.
func (s *Server) ListMerchantDeliveries(ctx context.Context, req *dispatchpb.ListMerchantDeliveriesRequest) (*dispatchpb.ListMerchantDeliveriesResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	deliveries, err := s.deliveries.ListMerchantDeliveries(ctx, userID, req.GetStatuses(), req.GetBusinessId(), int(req.GetLimit()))
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.ListMerchantDeliveriesResponse{Deliveries: toDeliveries(deliveries)}, nil
}

// MarkDeliveryReady records the merchant's confirmation that a sub-order is
// packed. Any authenticated caller may attempt it; the service checks that they
// own the merchant or are active manager/cashier staff, so anyone else gets
// NotFound.
func (s *Server) MarkDeliveryReady(ctx context.Context, req *dispatchpb.MarkDeliveryReadyRequest) (*dispatchpb.MarkDeliveryReadyResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	delivery, err := s.deliveries.MarkReady(ctx, userID, req.GetDeliveryId())
	if err != nil {
		return nil, deliveryError(err)
	}
	return &dispatchpb.MarkDeliveryReadyResponse{Delivery: toDelivery(delivery)}, nil
}

// EstimateDeliveryFare prices the courier tiers for a delivery leg. Like
// EstimateFare it is public: a quote needs no session.
func (s *Server) EstimateDeliveryFare(_ context.Context, req *dispatchpb.EstimateDeliveryFareRequest) (*dispatchpb.EstimateDeliveryFareResponse, error) {
	if req.GetDistanceKm() <= 0 || req.GetDurationMinutes() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "distance_km and duration_minutes must be greater than zero")
	}
	tierKeys := services.DeliveryTierOrder
	if key := strings.TrimSpace(req.GetVehicleType()); key != "" {
		if _, ok := services.DeliveryTierFor(key); !ok {
			return nil, status.Error(codes.InvalidArgument, "unknown delivery vehicle type")
		}
		tierKeys = []string{key}
	}

	estimates := make([]*dispatchpb.DeliveryFareEstimate, 0, len(tierKeys))
	for _, key := range tierKeys {
		tier, breakdown, err := services.EstimateDeliveryFare(services.DeliveryFareRequest{
			TierKey:           key,
			DistanceKm:        req.GetDistanceKm(),
			DurationMinutes:   req.GetDurationMinutes(),
			Weather:           services.WeatherCondition(req.GetWeather()),
			Traffic:           services.TrafficCondition(req.GetTraffic()),
			CurrentFuelPrice:  req.GetCurrentFuelPrice(),
			BaselineFuelPrice: req.GetBaselineFuelPrice(),
			PeakMultiplier:    req.GetPeakMultiplier(),
		})
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		estimates = append(estimates, &dispatchpb.DeliveryFareEstimate{
			TierKey:   key,
			TierName:  tier.Name,
			MinFare:   tier.MinFare,
			Breakdown: toFareBreakdown(breakdown),
		})
	}
	return &dispatchpb.EstimateDeliveryFareResponse{Estimates: estimates}, nil
}

func toDeliveries(deliveries []services.Delivery) []*dispatchpb.Delivery {
	out := make([]*dispatchpb.Delivery, 0, len(deliveries))
	for _, delivery := range deliveries {
		out = append(out, toDelivery(delivery))
	}
	return out
}

// deliveryError maps a delivery lifecycle error onto a gRPC status, mirroring
// rideError: conflicts keep the distinction the client needs.
func deliveryError(err error) error {
	switch {
	case errors.Is(err, services.ErrInvalidDelivery), errors.Is(err, services.ErrProofRequired):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrOrderNotDispatchable):
		return status.Error(codes.NotFound, "delivery order not found or already dispatched")
	case errors.Is(err, services.ErrDeliveryNotFound):
		return status.Error(codes.NotFound, "delivery not found")
	case errors.Is(err, services.ErrDeliveryState):
		return status.Error(codes.Aborted, "delivery is no longer in a state that allows this change")
	case errors.Is(err, services.ErrVendorNotReady), errors.Is(err, services.ErrDeliveryExpired):
		return status.Error(codes.Aborted, err.Error())
	case errors.Is(err, services.ErrDriverOffline):
		return status.Error(codes.FailedPrecondition, "driver is offline")
	case errors.Is(err, services.ErrVehicleCannotServe):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, services.ErrCourierBusy), errors.Is(err, services.ErrDriverBusy):
		return status.Error(codes.AlreadyExists, "driver already has an active job")
	case errors.Is(err, services.ErrDriverProfile):
		return status.Error(codes.FailedPrecondition, "driver profile not found")
	case errors.Is(err, services.ErrUnknownVehicleType),
		errors.Is(err, services.ErrVehicleNotForDelivery),
		errors.Is(err, services.ErrNoVehicleForCargo):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrNoEligibleCouriers):
		return status.Error(codes.Aborted, err.Error())
	default:
		return status.Error(codes.Unavailable, "delivery request failed")
	}
}

// toDelivery renders a stored delivery for the wire contract. driver_id is the
// courier's user id; see the dispatch.Delivery comment.
func toDelivery(delivery services.Delivery) *dispatchpb.Delivery {
	out := &dispatchpb.Delivery{
		Id:              delivery.ID,
		Status:          delivery.Status,
		OrderId:         delivery.OrderID,
		ParentOrderId:   delivery.ParentOrderID,
		Service:         delivery.Service,
		MerchantName:    delivery.MerchantName,
		MerchantId:      delivery.MerchantID,
		DriverId:        delivery.DriverID,
		DriverName:      delivery.DriverName,
		VehicleType:     delivery.VehicleType,
		CargoWeightKg:   delivery.CargoWeightKg,
		TotalAmount:     delivery.TotalAmount,
		Currency:        delivery.Currency,
		FareAmount:      delivery.FareAmount,
		FareCurrency:    delivery.FareCurrency,
		DistanceKm:      delivery.DistanceKm,
		DurationMinutes: delivery.DurationMinutes,
		DistanceMeters:  delivery.DistanceMeters,
		PickupLocation: &dispatchpb.GeoPoint{
			Latitude:  delivery.Pickup.Latitude,
			Longitude: delivery.Pickup.Longitude,
		},
		CreatedAt:           delivery.CreatedAt.UTC().Format(time.RFC3339),
		AcceptedAt:          rfc3339(delivery.AcceptedAt),
		PickedUpAt:          rfc3339(delivery.PickedUpAt),
		OutForDeliveryAt:    rfc3339(delivery.OutForDeliveryAt),
		DeliveredAt:         rfc3339(delivery.DeliveredAt),
		CompletedAt:         rfc3339(delivery.CompletedAt),
		CustomerConfirmedAt: rfc3339(delivery.CustomerConfirmedAt),
		CancelledAt:         rfc3339(delivery.CancelledAt),
		VendorReadyAt:       rfc3339(delivery.VendorReadyAt),
		ReleasedBy:          delivery.ReleasedBy,
		PickupProof:         toDeliveryProof(delivery.PickupProof),
		DropoffProof:        toDeliveryProof(delivery.DropoffProof),
		RecipientName:       delivery.RecipientName,
		RecipientIdProof:    toDeliveryProof(delivery.RecipientIDProof),
		ExpiresAt:           delivery.ExpiresAt.UTC().Format(time.RFC3339),
	}
	if delivery.Dropoff != nil {
		out.DropoffLocation = &dispatchpb.GeoPoint{
			Latitude:  delivery.Dropoff.Latitude,
			Longitude: delivery.Dropoff.Longitude,
		}
	}
	return out
}

// toDeliveryProof renders a proof, or nil when there is none.
func toDeliveryProof(proof *services.DeliveryProof) *dispatchpb.DeliveryProof {
	if proof == nil {
		return nil
	}
	return &dispatchpb.DeliveryProof{
		Id:              proof.ID,
		Kind:            proof.Kind,
		PhotoUrl:        proof.PhotoURL,
		TakenBy:         proof.TakenBy,
		TakenAt:         proof.TakenAt.UTC().Format(time.RFC3339),
		Status:          proof.Status,
		VerifiedBy:      proof.VerifiedBy,
		VerifiedAt:      rfc3339(proof.VerifiedAt),
		RejectionReason: proof.RejectionReason,
		Notes:           proof.Notes,
	}
}

// RateTrip records the caller's rating of the other party on a completed ride.
// Either party may rate; the service decides who the subject is.
func (s *Server) RateTrip(ctx context.Context, req *dispatchpb.RateTripRequest) (*dispatchpb.RateTripResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	rating, summary, err := s.ratings.RateTrip(ctx, userID, req.GetTripId(), services.NewRating{
		Score:   int(req.GetScore()),
		Kind:    req.GetKind(),
		Comment: req.GetComment(),
	})
	if err != nil {
		return nil, ratingError(err)
	}
	return &dispatchpb.RateTripResponse{Rating: toRating(rating), Summary: toRatingSummary(summary)}, nil
}

// ListTripRatings returns both sides' ratings on a ride the caller was party to.
func (s *Server) ListTripRatings(ctx context.Context, req *dispatchpb.ListTripRatingsRequest) (*dispatchpb.ListTripRatingsResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	ratings, err := s.ratings.ListTripRatings(ctx, userID, req.GetTripId())
	if err != nil {
		return nil, ratingError(err)
	}
	return &dispatchpb.ListTripRatingsResponse{Ratings: toRatings(ratings)}, nil
}

// RateDelivery records the caller's rating of the other party on a delivered
// order. Delivered (soft-completed) is enough.
func (s *Server) RateDelivery(ctx context.Context, req *dispatchpb.RateDeliveryRequest) (*dispatchpb.RateDeliveryResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	rating, summary, err := s.ratings.RateDelivery(ctx, userID, req.GetDeliveryId(), services.NewRating{
		Score:   int(req.GetScore()),
		Kind:    req.GetKind(),
		Comment: req.GetComment(),
	})
	if err != nil {
		return nil, ratingError(err)
	}
	return &dispatchpb.RateDeliveryResponse{Rating: toRating(rating), Summary: toRatingSummary(summary)}, nil
}

// ListDeliveryRatings returns both sides' ratings on a delivery. The customer,
// the courier and the merchant's staff may read them.
func (s *Server) ListDeliveryRatings(ctx context.Context, req *dispatchpb.ListDeliveryRatingsRequest) (*dispatchpb.ListDeliveryRatingsResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	ratings, err := s.ratings.ListDeliveryRatings(ctx, userID, req.GetDeliveryId())
	if err != nil {
		return nil, ratingError(err)
	}
	return &dispatchpb.ListDeliveryRatingsResponse{Ratings: toRatings(ratings)}, nil
}

// GetRatingSummary returns a person's reputation in one role. Any authenticated
// caller may read it: it is the reputation shown when a courier is offered a job.
func (s *Server) GetRatingSummary(ctx context.Context, req *dispatchpb.GetRatingSummaryRequest) (*dispatchpb.GetRatingSummaryResponse, error) {
	if _, err := authenticatedUserID(ctx, ""); err != nil {
		return nil, err
	}
	summary, err := s.ratings.RatingSummary(ctx, req.GetSubjectUserId(), req.GetSubjectRole())
	if err != nil {
		return nil, ratingError(err)
	}
	return &dispatchpb.GetRatingSummaryResponse{Summary: toRatingSummary(summary)}, nil
}

// ratingError maps a rating failure onto a gRPC status. A bad score or kind is
// the caller's mistake (InvalidArgument); a job the caller was not part of is
// NotFound so the endpoint cannot probe ids; an unfinished job is Aborted.
func ratingError(err error) error {
	switch {
	case errors.Is(err, services.ErrRatingInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrRatingNotFound):
		return status.Error(codes.NotFound, "rating target not found")
	case errors.Is(err, services.ErrRatingState):
		return status.Error(codes.Aborted, err.Error())
	default:
		return status.Error(codes.Unavailable, "rating request failed")
	}
}

func toRatings(ratings []services.Rating) []*dispatchpb.Rating {
	out := make([]*dispatchpb.Rating, 0, len(ratings))
	for _, rating := range ratings {
		out = append(out, toRating(rating))
	}
	return out
}

func toRating(rating services.Rating) *dispatchpb.Rating {
	return &dispatchpb.Rating{
		Id:            rating.ID,
		Service:       rating.Service,
		ReferenceId:   rating.ReferenceID,
		OrderId:       rating.OrderID,
		AuthorUserId:  rating.AuthorUserID,
		SubjectUserId: rating.SubjectUserID,
		SubjectRole:   rating.SubjectRole,
		Score:         int32(rating.Score),
		Kind:          rating.Kind,
		Comment:       rating.Comment,
		CreatedAt:     rating.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:     rating.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func toRatingSummary(summary services.RatingSummary) *dispatchpb.RatingSummary {
	return &dispatchpb.RatingSummary{
		SubjectUserId: summary.SubjectUserID,
		SubjectRole:   summary.SubjectRole,
		Count:         int32(summary.Count),
		AverageScore:  summary.AverageScore,
		Complaints:    int32(summary.Complaints),
		Compliments:   int32(summary.Compliments),
		Neutrals:      int32(summary.Neutrals),
	}
}

// ListDriverTasks returns the caller's active ride and delivery tasks.
func (s *Server) ListDriverTasks(ctx context.Context, _ *dispatchpb.ListDriverTasksRequest) (*dispatchpb.ListDriverTasksResponse, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing authenticated driver")
	}
	if !auth.HasRole(ctx, "driver") {
		return nil, status.Error(codes.PermissionDenied, "driver role required")
	}
	tasks, err := s.tasks.ActiveTasks(ctx, userID)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "could not load active driver tasks")
	}
	out := make([]*dispatchpb.DriverTask, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, &dispatchpb.DriverTask{
			Id:            task.ID,
			ServiceType:   task.ServiceType,
			Status:        task.Status,
			TotalAmount:   task.TotalAmount,
			Currency:      task.Currency,
			CustomerName:  task.CustomerName,
			MerchantName:  task.MerchantName,
			FareAmount:    task.FareAmount,
			FareCurrency:  task.FareCurrency,
			VendorReady:   task.VendorReady,
			Service:       task.Service,
			RecipientName: task.RecipientName,
			PickupLocation: &dispatchpb.GeoPoint{
				Latitude:  task.PickupLocation.Latitude,
				Longitude: task.PickupLocation.Longitude,
			},
			DropoffLocation: &dispatchpb.GeoPoint{
				Latitude:  task.DropoffLocation.Latitude,
				Longitude: task.DropoffLocation.Longitude,
			},
		})
	}
	return &dispatchpb.ListDriverTasksResponse{Tasks: out}, nil
}

// authenticatedUserID returns the caller's user id, optionally requiring a role.
func authenticatedUserID(ctx context.Context, role string) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok || userID == "" {
		return "", status.Error(codes.Unauthenticated, "missing authenticated user")
	}
	if role != "" && !auth.HasRole(ctx, role) {
		return "", status.Error(codes.PermissionDenied, role+" role required")
	}
	return userID, nil
}

// CreateTrip publishes a ride request for the authenticated rider.
func (s *Server) CreateTrip(ctx context.Context, req *dispatchpb.CreateTripRequest) (*dispatchpb.CreateTripResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	trip, err := s.rides.CreateTrip(ctx, userID, services.NewRide{
		Pickup:      services.Location{Latitude: req.GetPickupLat(), Longitude: req.GetPickupLng()},
		Dropoff:     services.Location{Latitude: req.GetDropoffLat(), Longitude: req.GetDropoffLng()},
		Amount:      req.GetAmount(),
		Currency:    req.GetCurrency(),
		VehicleType: req.GetVehicleType(),
	})
	if err != nil {
		return nil, rideError(err)
	}
	// polyline is populated when OSRM is configured; the client already treats
	// it as optional, so the straight-line fallback leaves it empty.
	return &dispatchpb.CreateTripResponse{Trip: toTrip(trip), Polyline: trip.Polyline}, nil
}

// ListRideRequests returns open requests near the authenticated driver.
func (s *Server) ListRideRequests(ctx context.Context, req *dispatchpb.ListRideRequestsRequest) (*dispatchpb.ListRideRequestsResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	requests, err := s.rides.ListRideRequests(ctx, driverID, int(req.GetLimit()))
	if err != nil {
		return nil, rideError(err)
	}
	out := make([]*dispatchpb.Trip, 0, len(requests))
	for _, request := range requests {
		out = append(out, toTrip(request))
	}
	return &dispatchpb.ListRideRequestsResponse{Requests: out}, nil
}

// AcceptTrip reserves the authenticated driver for a requested trip.
func (s *Server) AcceptTrip(ctx context.Context, req *dispatchpb.AcceptTripRequest) (*dispatchpb.AcceptTripResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	trip, err := s.rides.AcceptTrip(ctx, driverID, req.GetTripId())
	if err != nil {
		return nil, rideError(err)
	}
	return &dispatchpb.AcceptTripResponse{Trip: toTrip(trip)}, nil
}

// DeclineTrip records that the authenticated driver passed on an offer.
func (s *Server) DeclineTrip(ctx context.Context, req *dispatchpb.DeclineTripRequest) (*dispatchpb.DeclineTripResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	if err := s.rides.DeclineTrip(ctx, driverID, req.GetTripId(), req.GetReason()); err != nil {
		return nil, rideError(err)
	}
	return &dispatchpb.DeclineTripResponse{}, nil
}

// StartTrip moves an accepted trip to in_transit.
func (s *Server) StartTrip(ctx context.Context, req *dispatchpb.StartTripRequest) (*dispatchpb.StartTripResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	trip, err := s.rides.StartTrip(ctx, driverID, req.GetTripId())
	if err != nil {
		return nil, rideError(err)
	}
	return &dispatchpb.StartTripResponse{Trip: toTrip(trip)}, nil
}

// CompleteTrip closes an in_transit trip.
func (s *Server) CompleteTrip(ctx context.Context, req *dispatchpb.CompleteTripRequest) (*dispatchpb.CompleteTripResponse, error) {
	driverID, err := authenticatedUserID(ctx, "driver")
	if err != nil {
		return nil, err
	}
	trip, err := s.rides.CompleteTrip(ctx, driverID, req.GetTripId())
	if err != nil {
		return nil, rideError(err)
	}
	return &dispatchpb.CompleteTripResponse{Trip: toTrip(trip)}, nil
}

// CancelTrip withdraws an open trip. Either party may cancel.
func (s *Server) CancelTrip(ctx context.Context, req *dispatchpb.CancelTripRequest) (*dispatchpb.CancelTripResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	trip, err := s.rides.CancelTrip(ctx, userID, req.GetTripId(), req.GetReason())
	if err != nil {
		return nil, rideError(err)
	}
	return &dispatchpb.CancelTripResponse{Trip: toTrip(trip)}, nil
}

// GetTrip returns a trip the caller is party to.
func (s *Server) GetTrip(ctx context.Context, req *dispatchpb.GetTripRequest) (*dispatchpb.GetTripResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	trip, err := s.rides.GetTrip(ctx, userID, req.GetTripId())
	if err != nil {
		return nil, rideError(err)
	}
	return &dispatchpb.GetTripResponse{Trip: toTrip(trip)}, nil
}

// ListRideHistory returns the caller's completed rides.
func (s *Server) ListRideHistory(ctx context.Context, req *dispatchpb.ListRideHistoryRequest) (*dispatchpb.ListRideHistoryResponse, error) {
	userID, err := authenticatedUserID(ctx, "")
	if err != nil {
		return nil, err
	}
	trips, err := s.rides.ListRideHistory(ctx, userID, int(req.GetLimit()))
	if err != nil {
		return nil, rideError(err)
	}
	out := make([]*dispatchpb.Trip, 0, len(trips))
	for _, trip := range trips {
		out = append(out, toTrip(trip))
	}
	return &dispatchpb.ListRideHistoryResponse{Trips: out}, nil
}

// rideError maps a ride lifecycle error onto a gRPC status. Conflicts keep the
// distinction the client needs: a lost race (Aborted) versus a driver or rider
// who is already busy (AlreadyExists).
func rideError(err error) error {
	switch {
	case errors.Is(err, services.ErrInvalidRide):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrRideNotFound):
		return status.Error(codes.NotFound, "ride not found")
	case errors.Is(err, services.ErrRideState):
		return status.Error(codes.Aborted, "ride is no longer in a state that allows this change")
	case errors.Is(err, services.ErrRideExpired):
		return status.Error(codes.Aborted, "ride request has expired")
	case errors.Is(err, services.ErrDriverBusy):
		return status.Error(codes.AlreadyExists, "driver already has an active ride")
	case errors.Is(err, services.ErrRiderBusy):
		return status.Error(codes.AlreadyExists, "rider already has an open ride")
	case errors.Is(err, services.ErrDriverProfile):
		return status.Error(codes.FailedPrecondition, "driver profile not found")
	case errors.Is(err, services.ErrDriverOffline):
		return status.Error(codes.FailedPrecondition, "driver is offline")
	case errors.Is(err, services.ErrUnknownVehicleType), errors.Is(err, services.ErrVehicleNotForRide):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrVehicleCannotServe):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return status.Error(codes.Internal, "ride request failed")
	}
}

// toTrip renders a stored trip for the wire contract. driver_id is the driver's
// user id; see the dispatch.Trip comment.
func toTrip(trip services.Trip) *dispatchpb.Trip {
	return &dispatchpb.Trip{
		Id:              trip.ID,
		Status:          trip.Status,
		DriverId:        trip.DriverID,
		DriverName:      trip.DriverName,
		TotalAmount:     trip.TotalAmount,
		Currency:        trip.Currency,
		VehicleType:     trip.VehicleType,
		DistanceMeters:  trip.DistanceMeters,
		DistanceKm:      trip.DistanceKm,
		DurationMinutes: trip.DurationMinutes,
		EtaMinutes:      trip.ETAMinutes,
		PickupLocation: &dispatchpb.GeoPoint{
			Latitude:  trip.Pickup.Latitude,
			Longitude: trip.Pickup.Longitude,
		},
		DropoffLocation: &dispatchpb.GeoPoint{
			Latitude:  trip.Dropoff.Latitude,
			Longitude: trip.Dropoff.Longitude,
		},
		CreatedAt:    trip.CreatedAt.UTC().Format(time.RFC3339),
		AcceptedAt:   rfc3339(trip.AcceptedAt),
		StartedAt:    rfc3339(trip.StartedAt),
		CompletedAt:  rfc3339(trip.CompletedAt),
		ExpiresAt:    trip.ExpiresAt.UTC().Format(time.RFC3339),
		CancelledAt:  rfc3339(trip.CancelledAt),
		CancelledBy:  trip.CancelledBy,
		CancelReason: trip.CancelReason,
	}
}

// toVehicleType renders a bookable tier for the wire contract.
func toVehicleType(vehicle services.VehicleType) *dispatchpb.VehicleType {
	return &dispatchpb.VehicleType{
		Id:                vehicle.ID,
		Key:               vehicle.Key,
		Name:              vehicle.Name,
		VehicleClass:      vehicle.Class,
		PassengerCapacity: int32(vehicle.PassengerCapacity),
		CargoCapacityKg:   vehicle.CargoCapacityKg,
		Services:          vehicle.Services,
	}
}

func rfc3339(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

// derefString flattens an optional string from the database layer to a proto
// scalar, where the zero value is the empty string.
func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
