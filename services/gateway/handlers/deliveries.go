package handlers

import (
	"net/http"
	"strings"

	dispatchpb "ehub/proto/dispatch"

	"github.com/gin-gonic/gin"
)

// ListDeliveryRequests returns open deliveries near the caller's last known
// location. Driver-only.
func (g *Gateway) ListDeliveryRequests(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListDeliveryRequests(c.Request.Context(), &dispatchpb.ListDeliveryRequestsRequest{
		Limit: int32(parseInt(c.Query("limit"), 20)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// AcceptDelivery reserves the caller (a courier) for a requested delivery.
func (g *Gateway) AcceptDelivery(c *gin.Context) {
	resp, err := g.clients.Dispatch.AcceptDelivery(c.Request.Context(), &dispatchpb.AcceptDeliveryRequest{
		DeliveryId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// DeclineDelivery records that the courier passed on an offer. The delivery
// stays open to other couriers and disappears from this courier's feed.
func (g *Gateway) DeclineDelivery(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	// A bare POST is a plain pass; only parse a body when one was sent.
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			writeProblem(c, http.StatusBadRequest, "invalid decline request")
			return
		}
	}
	if _, err := g.clients.Dispatch.DeclineDelivery(c.Request.Context(), &dispatchpb.DeclineDeliveryRequest{
		DeliveryId: c.Param("id"),
		Reason:     body.Reason,
	}); err != nil {
		writeGRPCError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// PickUpDelivery records the courier's collection and its required pickup photo.
// The body is `{"photo_url":"https://...","notes":"..."}`. Driver-only.
func (g *Gateway) PickUpDelivery(c *gin.Context) {
	var body deliveryProofBody
	if !bindOptionalJSON(c, &body) {
		return
	}
	resp, err := g.clients.Dispatch.PickUpDelivery(c.Request.Context(), &dispatchpb.PickUpDeliveryRequest{
		DeliveryId: c.Param("id"),
		PhotoUrl:   body.PhotoURL,
		Notes:      body.Notes,
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CompleteDelivery records the courier's dropoff photo and soft-completes the
// delivery. Driver-only.
func (g *Gateway) CompleteDelivery(c *gin.Context) {
	var body deliveryProofBody
	if !bindOptionalJSON(c, &body) {
		return
	}
	resp, err := g.clients.Dispatch.CompleteDelivery(c.Request.Context(), &dispatchpb.CompleteDeliveryRequest{
		DeliveryId:          c.Param("id"),
		PhotoUrl:            body.PhotoURL,
		Notes:               body.Notes,
		RecipientIdPhotoUrl: body.RecipientIDPhotoURL,
		RecipientName:       body.RecipientName,
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ReleaseDelivery is the merchant cashier verifying the pickup photo and
// marking the order out for delivery. The service checks merchant membership.
func (g *Gateway) ReleaseDelivery(c *gin.Context) {
	resp, err := g.clients.Dispatch.ReleaseDelivery(c.Request.Context(), &dispatchpb.ReleaseDeliveryRequest{
		DeliveryId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// RejectDeliveryProof rejects the courier's pickup photo; the courier can retake
// it. The body is optional: `{"reason":"wrong order"}`.
func (g *Gateway) RejectDeliveryProof(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	if !bindOptionalJSON(c, &body) {
		return
	}
	resp, err := g.clients.Dispatch.RejectDeliveryProof(c.Request.Context(), &dispatchpb.RejectDeliveryProofRequest{
		DeliveryId: c.Param("id"),
		Reason:     body.Reason,
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ConfirmDelivery is the customer confirming receipt of a delivered order.
func (g *Gateway) ConfirmDelivery(c *gin.Context) {
	resp, err := g.clients.Dispatch.ConfirmDelivery(c.Request.Context(), &dispatchpb.ConfirmDeliveryRequest{
		DeliveryId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListMerchantDeliveries is the cashier/owner queue for every business the
// caller manages. `statuses` is an optional comma-separated filter.
func (g *Gateway) ListMerchantDeliveries(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListMerchantDeliveries(c.Request.Context(), &dispatchpb.ListMerchantDeliveriesRequest{
		Statuses:   splitCSV(c.Query("statuses")),
		BusinessId: c.Query("business_id"),
		Limit:      int32(parseInt(c.Query("limit"), 50)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// deliveryProofBody is the courier's evidence for a pickup/dropoff step.
// RecipientIDPhotoURL and RecipientName are required only for a liquor
// completion, where the courier proves the national ID at the door.
type deliveryProofBody struct {
	PhotoURL            string `json:"photo_url"`
	Notes               string `json:"notes"`
	RecipientIDPhotoURL string `json:"recipient_id_photo_url"`
	RecipientName       string `json:"recipient_name"`
}

// bindOptionalJSON parses a JSON body when one was sent, writing a 400 and
// returning false on malformed input. An empty body is valid.
func bindOptionalJSON(c *gin.Context, target any) bool {
	if c.Request.ContentLength <= 0 {
		return true
	}
	if err := c.ShouldBindJSON(target); err != nil {
		writeProblem(c, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// splitCSV turns "picked_up,assigned" into a slice, dropping blanks.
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

// CancelDelivery withdraws a delivery that has not been picked up. Either the
// customer or the assigned courier may cancel.
func (g *Gateway) CancelDelivery(c *gin.Context) {
	resp, err := g.clients.Dispatch.CancelDelivery(c.Request.Context(), &dispatchpb.CancelDeliveryRequest{
		DeliveryId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetDelivery returns a delivery the caller is party to.
func (g *Gateway) GetDelivery(c *gin.Context) {
	resp, err := g.clients.Dispatch.GetDelivery(c.Request.Context(), &dispatchpb.GetDeliveryRequest{
		DeliveryId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListDeliveryHistory returns the caller's finished deliveries. Driver-only.
func (g *Gateway) ListDeliveryHistory(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListDeliveryHistory(c.Request.Context(), &dispatchpb.ListDeliveryHistoryRequest{
		Limit: int32(parseInt(c.Query("limit"), 20)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// MarkDeliveryReady records the merchant's confirmation that a sub-order is
// packed. Any session may attempt it; the dispatch service checks that the
// caller owns the merchant.
func (g *Gateway) MarkDeliveryReady(c *gin.Context) {
	resp, err := g.clients.Dispatch.MarkDeliveryReady(c.Request.Context(), &dispatchpb.MarkDeliveryReadyRequest{
		DeliveryId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// EstimateDeliveryFare prices the courier tiers for a delivery leg. The quote
// and the fare charged at publish share one implementation in dispatch.
func (g *Gateway) EstimateDeliveryFare(c *gin.Context) {
	req := &dispatchpb.EstimateDeliveryFareRequest{
		DistanceKm:        parseFloat(c.Query("distance_km")),
		DurationMinutes:   parseFloat(c.Query("duration_minutes")),
		VehicleType:       c.Query("vehicle_type"),
		Weather:           c.Query("weather"),
		Traffic:           c.Query("traffic"),
		CurrentFuelPrice:  parseFloat(c.Query("current_fuel_price")),
		BaselineFuelPrice: parseFloat(c.Query("baseline_fuel_price")),
		PeakMultiplier:    parseFloat(c.Query("peak_multiplier")),
	}
	if req.GetDistanceKm() <= 0 || req.GetDurationMinutes() <= 0 {
		writeProblem(c, http.StatusBadRequest, "distance_km and duration_minutes must be greater than zero")
		return
	}
	resp, err := g.clients.Dispatch.EstimateDeliveryFare(c.Request.Context(), req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListOrderDeliveries returns one checkout group's courier tasks, for the
// customer tracking their order.
func (g *Gateway) ListOrderDeliveries(c *gin.Context) {
	if c.Param("id") == "" {
		writeProblem(c, http.StatusBadRequest, "order id is required")
		return
	}
	resp, err := g.clients.Dispatch.ListOrderDeliveries(c.Request.Context(), &dispatchpb.ListOrderDeliveriesRequest{
		ParentOrderId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
