package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

// DeliveryPublisher is satisfied by services.DeliveryService.
type DeliveryPublisher interface {
	Publish(ctx context.Context, customerID string, request services.PublishRequest) (services.PublishResult, error)
}

type DeliveryRequestsHandler struct{ publisher DeliveryPublisher }

func NewDeliveryRequestsHandler(publisher DeliveryPublisher) *DeliveryRequestsHandler {
	return &DeliveryRequestsHandler{publisher: publisher}
}

// Request publishes a courier task for each pending vendor sub-order of the
// caller's checkout group.
func (h *DeliveryRequestsHandler) Request(c *gin.Context) {
	var request struct {
		ParentOrderID string `json:"parent_order_id"`
		// The rider names a tier, or gives a weight and lets dispatch pick the
		// cheapest vehicle that can carry it. Both optional.
		VehicleType   string  `json:"vehicle_type"`
		CargoWeightKg float64 `json:"cargo_weight_kg"`
	}
	if err := c.ShouldBindJSON(&request); err != nil || strings.TrimSpace(request.ParentOrderID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "parent_order_id is required"})
		return
	}
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	result, err := h.publisher.Publish(c.Request.Context(), userID, services.PublishRequest{
		ParentOrderID:  request.ParentOrderID,
		VehicleTypeKey: request.VehicleType,
		WeightKg:       request.CargoWeightKg,
	})
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	deliveries := make([]gin.H, 0, len(result.Deliveries))
	for _, delivery := range result.Deliveries {
		deliveries = append(deliveries, deliveryJSON(delivery))
	}
	c.JSON(http.StatusAccepted, gin.H{
		"order_id":            result.ParentOrderID,
		"status":              result.Status,
		"courier_eta_minutes": result.CourierETA,
		"nearby_couriers":     result.NearbyCouriers,
		"vehicle_type":        result.VehicleType,
		"vehicle_class":       result.VehicleClass,
		"cargo_capacity_kg":   result.CargoCapacityKg,
		"deliveries":          deliveries,
	})
}

// writeDeliveryError mirrors grpcserver.deliveryError. A load nothing can carry
// or a tier that cannot take deliveries is the caller's mistake (400); a lost
// publication race is a conflict; an order that is not dispatchable is a 404.
func writeDeliveryError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrInvalidDelivery), errors.Is(err, services.ErrProofRequired):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrOrderNotDispatchable):
		c.JSON(http.StatusNotFound, gin.H{"error": "delivery order not found or already dispatched"})
	case errors.Is(err, services.ErrDeliveryNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "delivery not found"})
	case errors.Is(err, services.ErrDeliveryState):
		c.JSON(http.StatusConflict, gin.H{"error": "delivery is no longer in a state that allows this change"})
	case errors.Is(err, services.ErrVendorNotReady), errors.Is(err, services.ErrDeliveryExpired):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrCourierBusy), errors.Is(err, services.ErrDriverBusy):
		c.JSON(http.StatusConflict, gin.H{"error": "driver already has an active job"})
	case errors.Is(err, services.ErrDriverProfile):
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": "driver profile not found"})
	case errors.Is(err, services.ErrDriverOffline), errors.Is(err, services.ErrVehicleCannotServe):
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrUnknownVehicleType),
		errors.Is(err, services.ErrVehicleNotForDelivery),
		errors.Is(err, services.ErrNoVehicleForCargo):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrNoEligibleCouriers):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "delivery request failed"})
	}
}
