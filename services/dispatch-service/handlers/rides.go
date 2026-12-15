package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ehub/dispatch/services"
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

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

// RidesHandler serves the ride lifecycle over HTTP. The gateway is the normal
// path to these operations, so this mirrors its behaviour for direct callers.
type RidesHandler struct{ rides RideLifecycle }

func NewRidesHandler(rides RideLifecycle) *RidesHandler { return &RidesHandler{rides: rides} }

type createTripRequest struct {
	PickupLat  *float64 `json:"pickup_lat"`
	PickupLng  *float64 `json:"pickup_lng"`
	DropoffLat *float64 `json:"dropoff_lat"`
	DropoffLng *float64 `json:"dropoff_lng"`
	Amount     float64  `json:"amount"`
	Currency   string   `json:"currency"`
	// Tier key the rider chose (see ListVehicleTypes). Unknown keys are rejected.
	VehicleType string `json:"vehicle_type"`
}

func (h *RidesHandler) Create(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request createTripRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid ride request"})
		return
	}
	if request.PickupLat == nil || request.PickupLng == nil || request.DropoffLat == nil || request.DropoffLng == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "pickup and dropoff coordinates are required"})
		return
	}
	trip, err := h.rides.CreateTrip(c.Request.Context(), userID, services.NewRide{
		Pickup:      services.Location{Latitude: *request.PickupLat, Longitude: *request.PickupLng},
		Dropoff:     services.Location{Latitude: *request.DropoffLat, Longitude: *request.DropoffLng},
		Amount:      request.Amount,
		Currency:    request.Currency,
		VehicleType: request.VehicleType,
	})
	if err != nil {
		writeRideError(c, err)
		return
	}
	// `polyline` is populated when OSRM is configured and returned the route;
	// it stays empty on the straight-line fallback.
	c.JSON(http.StatusCreated, gin.H{"trip": tripJSON(trip)})
}

func (h *RidesHandler) Requests(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	requests, err := h.rides.ListRideRequests(c.Request.Context(), userID, queryInt(c, "limit", 20))
	if err != nil {
		writeRideError(c, err)
		return
	}
	out := make([]gin.H, 0, len(requests))
	for _, request := range requests {
		out = append(out, tripJSON(request))
	}
	c.JSON(http.StatusOK, out)
}

func (h *RidesHandler) Accept(c *gin.Context)   { h.driverTransition(c, h.rides.AcceptTrip) }
func (h *RidesHandler) Start(c *gin.Context)    { h.driverTransition(c, h.rides.StartTrip) }
func (h *RidesHandler) Complete(c *gin.Context) { h.driverTransition(c, h.rides.CompleteTrip) }

// Decline records that the driver passed on an offer. The body is optional:
// {"reason":"too far"} adds telemetry, an empty body is a plain pass.
func (h *RidesHandler) Decline(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	var request struct {
		Reason string `json:"reason"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid decline request"})
			return
		}
	}
	if err := h.rides.DeclineTrip(c.Request.Context(), userID, c.Param("tripID"), request.Reason); err != nil {
		writeRideError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *RidesHandler) driverTransition(c *gin.Context, apply func(context.Context, string, string) (services.Trip, error)) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	trip, err := apply(c.Request.Context(), userID, c.Param("tripID"))
	if err != nil {
		writeRideError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"trip": tripJSON(trip)})
}

func (h *RidesHandler) Cancel(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		Reason string `json:"reason"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cancellation request"})
			return
		}
	}
	trip, err := h.rides.CancelTrip(c.Request.Context(), userID, c.Param("tripID"), request.Reason)
	if err != nil {
		writeRideError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"trip": tripJSON(trip)})
}

func (h *RidesHandler) Get(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	trip, err := h.rides.GetTrip(c.Request.Context(), userID, c.Param("tripID"))
	if err != nil {
		writeRideError(c, err)
		return
	}
	c.JSON(http.StatusOK, tripJSON(trip))
}

func (h *RidesHandler) History(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	trips, err := h.rides.ListRideHistory(c.Request.Context(), userID, queryInt(c, "limit", 20))
	if err != nil {
		writeRideError(c, err)
		return
	}
	out := make([]gin.H, 0, len(trips))
	for _, trip := range trips {
		out = append(out, tripJSON(trip))
	}
	c.JSON(http.StatusOK, out)
}

// writeRideError mirrors the gRPC mapping in grpcserver.rideError: a lost race
// and a busy driver are both conflicts, but only the latter names the reason.
func writeRideError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrInvalidRide):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrRideNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "ride not found"})
	case errors.Is(err, services.ErrRideState):
		c.JSON(http.StatusConflict, gin.H{"error": "ride is no longer in a state that allows this change"})
	case errors.Is(err, services.ErrRideExpired):
		c.JSON(http.StatusConflict, gin.H{"error": "ride request has expired"})
	case errors.Is(err, services.ErrDriverBusy):
		c.JSON(http.StatusConflict, gin.H{"error": "driver already has an active ride"})
	case errors.Is(err, services.ErrRiderBusy):
		c.JSON(http.StatusConflict, gin.H{"error": "rider already has an open ride"})
	case errors.Is(err, services.ErrDriverProfile):
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": "driver profile not found"})
	case errors.Is(err, services.ErrDriverOffline):
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": "driver is offline"})
	case errors.Is(err, services.ErrUnknownVehicleType), errors.Is(err, services.ErrVehicleNotForRide):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrVehicleCannotServe):
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "ride request failed"})
	}
}

func tripJSON(trip services.Trip) gin.H {
	return gin.H{
		"id":               trip.ID,
		"status":           trip.Status,
		"driver_id":        trip.DriverID,
		"driver_name":      trip.DriverName,
		"total_amount":     trip.TotalAmount,
		"currency":         trip.Currency,
		"vehicle_type":     trip.VehicleType,
		"distance_km":      trip.DistanceKm,
		"duration_minutes": trip.DurationMinutes,
		"distance_meters":  trip.DistanceMeters,
		"eta_minutes":      trip.ETAMinutes,
		"polyline":         trip.Polyline,
		"pickup_location": gin.H{
			"latitude":  trip.Pickup.Latitude,
			"longitude": trip.Pickup.Longitude,
		},
		"dropoff_location": gin.H{
			"latitude":  trip.Dropoff.Latitude,
			"longitude": trip.Dropoff.Longitude,
		},
		"created_at":    trip.CreatedAt.UTC().Format(time.RFC3339),
		"accepted_at":   formatOptionalTime(trip.AcceptedAt),
		"started_at":    formatOptionalTime(trip.StartedAt),
		"completed_at":  formatOptionalTime(trip.CompletedAt),
		"cancelled_at":  formatOptionalTime(trip.CancelledAt),
		"cancelled_by":  trip.CancelledBy,
		"cancel_reason": trip.CancelReason,
		"expires_at":    trip.ExpiresAt.UTC().Format(time.RFC3339),
	}
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

// sessionUserID reads the identity recorded by RequireSession/RequireDriverSession.
func sessionUserID(c *gin.Context) (string, bool) {
	value, exists := c.Get(auth.GinContextUserID)
	userID, ok := value.(string)
	if !exists || !ok || userID == "" {
		return "", false
	}
	return userID, true
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}
