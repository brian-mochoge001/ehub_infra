package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

// DeliveryLifecycle is satisfied by services.DeliveryService.
type DeliveryLifecycle interface {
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

// DeliveriesHandler serves the delivery lifecycle over HTTP. The gateway is the
// normal path to these operations, so this mirrors its behaviour for direct
// callers.
type DeliveriesHandler struct{ deliveries DeliveryLifecycle }

func NewDeliveriesHandler(deliveries DeliveryLifecycle) *DeliveriesHandler {
	return &DeliveriesHandler{deliveries: deliveries}
}

// Requests serves the courier offer feed.
func (h *DeliveriesHandler) Requests(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	requests, err := h.deliveries.ListRequests(c.Request.Context(), userID, queryInt(c, "limit", 20))
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, deliveriesJSON(requests))
}

func (h *DeliveriesHandler) Accept(c *gin.Context) {
	h.driverTransition(c, func(ctx context.Context, userID, deliveryID string) (services.Delivery, error) {
		return h.deliveries.Accept(ctx, userID, deliveryID)
	})
}

// PickUp records the courier's collection and its required pickup photo. The
// body carries `{"photo_url":"https://...","notes":"..."}`; a missing photo is a
// 400.
func (h *DeliveriesHandler) PickUp(c *gin.Context) {
	h.proofTransition(c, h.deliveries.PickUp)
}

// Complete records the courier's dropoff photo and closes the delivery soft.
// For liquor, the body must also carry the recipient's national-ID photo and
// the name read from that ID.
func (h *DeliveriesHandler) Complete(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	var request struct {
		PhotoURL            string `json:"photo_url"`
		Notes               string `json:"notes"`
		RecipientIDPhotoURL string `json:"recipient_id_photo_url"`
		RecipientName       string `json:"recipient_name"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid delivery proof"})
			return
		}
	}
	delivery, err := h.deliveries.Deliver(c.Request.Context(), userID, c.Param("deliveryID"), services.DeliveryCompletion{
		PhotoURL:            request.PhotoURL,
		Notes:               request.Notes,
		RecipientIDPhotoURL: request.RecipientIDPhotoURL,
		RecipientName:       request.RecipientName,
	})
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"delivery": deliveryJSON(delivery)})
}

// Decline records that the courier passed on an offer. The delivery stays open
// to other couriers and disappears from this courier's feed. The body is
// optional: `{"reason":"too far"}` adds telemetry, an empty body is a plain pass.
func (h *DeliveriesHandler) Decline(c *gin.Context) {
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
	if err := h.deliveries.Decline(c.Request.Context(), userID, c.Param("deliveryID"), request.Reason); err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *DeliveriesHandler) driverTransition(c *gin.Context, apply func(context.Context, string, string) (services.Delivery, error)) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	delivery, err := apply(c.Request.Context(), userID, c.Param("deliveryID"))
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"delivery": deliveryJSON(delivery)})
}

func (h *DeliveriesHandler) proofTransition(c *gin.Context, apply func(context.Context, string, string, string, string) (services.Delivery, error)) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	var request struct {
		PhotoURL string `json:"photo_url"`
		Notes    string `json:"notes"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid delivery proof"})
			return
		}
	}
	delivery, err := apply(c.Request.Context(), userID, c.Param("deliveryID"), request.PhotoURL, request.Notes)
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"delivery": deliveryJSON(delivery)})
}

// Ready records the merchant's confirmation that a sub-order is packed and can
// be collected. Any authenticated caller may attempt it; the service checks that
// they own the merchant or are active manager/cashier staff.
func (h *DeliveriesHandler) Ready(c *gin.Context) {
	h.sessionTransition(c, h.deliveries.MarkReady)
}

// Release is the cashier verifying the pickup photo and marking the order out
// for delivery. The service checks merchant membership.
func (h *DeliveriesHandler) Release(c *gin.Context) {
	h.sessionTransition(c, h.deliveries.Release)
}

// Confirm is the customer confirming receipt. The service checks that the
// caller is the delivery's customer.
func (h *DeliveriesHandler) Confirm(c *gin.Context) {
	h.sessionTransition(c, h.deliveries.Confirm)
}

// RejectPickup records the merchant's rejection of the courier's pickup photo.
// The body is `{"reason":"wrong order"}`; the reason is shown to the courier.
func (h *DeliveriesHandler) RejectPickup(c *gin.Context) {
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
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid proof rejection"})
			return
		}
	}
	delivery, err := h.deliveries.RejectPickupProof(c.Request.Context(), userID, c.Param("deliveryID"), request.Reason)
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"delivery": deliveryJSON(delivery)})
}

func (h *DeliveriesHandler) sessionTransition(c *gin.Context, apply func(context.Context, string, string) (services.Delivery, error)) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	delivery, err := apply(c.Request.Context(), userID, c.Param("deliveryID"))
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"delivery": deliveryJSON(delivery)})
}

// Cancel withdraws a delivery. Either the customer or the assigned courier may
// cancel, so any session is accepted and the service decides.
func (h *DeliveriesHandler) Cancel(c *gin.Context) {
	h.sessionTransition(c, h.deliveries.Cancel)
}

// Get returns a delivery the caller is party to.
func (h *DeliveriesHandler) Get(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	delivery, err := h.deliveries.Get(c.Request.Context(), userID, c.Param("deliveryID"))
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, deliveryJSON(delivery))
}

// History returns the courier's finished deliveries.
func (h *DeliveriesHandler) History(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	history, err := h.deliveries.ListHistory(c.Request.Context(), userID, queryInt(c, "limit", 20))
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, deliveriesJSON(history))
}

// MerchantDeliveries is the cashier/owner order queue. `statuses` is an optional
// comma-separated filter (for example `picked_up` for orders awaiting release).
func (h *DeliveriesHandler) MerchantDeliveries(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	deliveries, err := h.deliveries.ListMerchantDeliveries(
		c.Request.Context(),
		userID,
		splitCSV(c.Query("statuses")),
		c.Query("business_id"),
		queryInt(c, "limit", 50),
	)
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, deliveriesJSON(deliveries))
}

// OrderDeliveries lists one checkout group's deliveries for the customer
// tracking their order.
func (h *DeliveriesHandler) OrderDeliveries(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	deliveries, err := h.deliveries.ListOrderDeliveries(c.Request.Context(), userID, c.Param("orderID"))
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, deliveriesJSON(deliveries))
}

func deliveriesJSON(deliveries []services.Delivery) []gin.H {
	out := make([]gin.H, 0, len(deliveries))
	for _, delivery := range deliveries {
		out = append(out, deliveryJSON(delivery))
	}
	return out
}

func deliveryJSON(delivery services.Delivery) gin.H {
	out := gin.H{
		"id":               delivery.ID,
		"status":           delivery.Status,
		"order_id":         delivery.OrderID,
		"parent_order_id":  delivery.ParentOrderID,
		"service":          delivery.Service,
		"merchant_id":      delivery.MerchantID,
		"merchant_name":    delivery.MerchantName,
		"recipient_name":   delivery.RecipientName,
		"driver_id":        delivery.DriverID,
		"driver_name":      delivery.DriverName,
		"vehicle_type":     delivery.VehicleType,
		"cargo_weight_kg":  delivery.CargoWeightKg,
		"total_amount":     delivery.TotalAmount,
		"currency":         delivery.Currency,
		"fare_amount":      delivery.FareAmount,
		"fare_currency":    delivery.FareCurrency,
		"distance_km":      delivery.DistanceKm,
		"duration_minutes": delivery.DurationMinutes,
		"pickup_location": gin.H{
			"latitude":  delivery.Pickup.Latitude,
			"longitude": delivery.Pickup.Longitude,
		},
		"created_at":            delivery.CreatedAt.UTC().Format(time.RFC3339),
		"accepted_at":           formatOptionalTime(delivery.AcceptedAt),
		"picked_up_at":          formatOptionalTime(delivery.PickedUpAt),
		"out_for_delivery_at":   formatOptionalTime(delivery.OutForDeliveryAt),
		"delivered_at":          formatOptionalTime(delivery.DeliveredAt),
		"completed_at":          formatOptionalTime(delivery.CompletedAt),
		"customer_confirmed_at": formatOptionalTime(delivery.CustomerConfirmedAt),
		"cancelled_at":          formatOptionalTime(delivery.CancelledAt),
		"vendor_ready_at":       formatOptionalTime(delivery.VendorReadyAt),
		"released_by":           delivery.ReleasedBy,
		"pickup_proof":          proofJSON(delivery.PickupProof),
		"dropoff_proof":         proofJSON(delivery.DropoffProof),
		"recipient_id_proof":    proofJSON(delivery.RecipientIDProof),
	}
	if delivery.DistanceMeters > 0 {
		out["distance_meters"] = delivery.DistanceMeters
	}
	if delivery.Dropoff != nil {
		out["dropoff_location"] = gin.H{
			"latitude":  delivery.Dropoff.Latitude,
			"longitude": delivery.Dropoff.Longitude,
		}
	}
	return out
}

func proofJSON(proof *services.DeliveryProof) gin.H {
	if proof == nil {
		return nil
	}
	return gin.H{
		"id":               proof.ID,
		"kind":             proof.Kind,
		"photo_url":        proof.PhotoURL,
		"taken_by":         proof.TakenBy,
		"taken_at":         proof.TakenAt.UTC().Format(time.RFC3339),
		"status":           proof.Status,
		"verified_by":      proof.VerifiedBy,
		"verified_at":      formatOptionalTime(proof.VerifiedAt),
		"rejection_reason": proof.RejectionReason,
		"notes":            proof.Notes,
	}
}

func splitCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
