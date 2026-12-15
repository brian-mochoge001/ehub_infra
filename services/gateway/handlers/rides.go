package handlers

import (
	"net/http"

	dispatchpb "ehub/proto/dispatch"

	"github.com/gin-gonic/gin"
)

// CreateTrip requests a ride for the authenticated user. The response wraps the
// created trip; `polyline` is absent until a routing provider is wired in.
func (g *Gateway) CreateTrip(c *gin.Context) {
	var req dispatchpb.CreateTripRequest
	if !bindProto(c, &req) {
		return
	}
	if req.GetPickupLat() == 0 || req.GetPickupLng() == 0 {
		writeProblem(c, http.StatusBadRequest, "pickup_lat and pickup_lng are required")
		return
	}
	if req.GetDropoffLat() == 0 || req.GetDropoffLng() == 0 {
		writeProblem(c, http.StatusBadRequest, "dropoff_lat and dropoff_lng are required")
		return
	}
	// amount is intentionally ignored: dispatch prices the leg server-side.
	resp, err := g.clients.Dispatch.CreateTrip(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// GetTrip returns a trip the caller is party to (rider or assigned driver).
func (g *Gateway) GetTrip(c *gin.Context) {
	resp, err := g.clients.Dispatch.GetTrip(c.Request.Context(), &dispatchpb.GetTripRequest{
		TripId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CancelTrip withdraws an open trip. Either party may cancel.
func (g *Gateway) CancelTrip(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	if !bindOptionalJSON(c, &body) {
		return
	}
	resp, err := g.clients.Dispatch.CancelTrip(c.Request.Context(), &dispatchpb.CancelTripRequest{
		TripId: c.Param("id"),
		Reason: body.Reason,
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListRideHistory returns the caller's completed rides.
func (g *Gateway) ListRideHistory(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListRideHistory(c.Request.Context(), &dispatchpb.ListRideHistoryRequest{
		Limit: int32(parseInt(c.Query("limit"), 20)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListRideRequests returns open ride requests near the caller's last known
// location. Driver-only.
func (g *Gateway) ListRideRequests(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListRideRequests(c.Request.Context(), &dispatchpb.ListRideRequestsRequest{
		Limit: int32(parseInt(c.Query("limit"), 20)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// AcceptTrip reserves the caller (a driver) for a requested trip.
func (g *Gateway) AcceptTrip(c *gin.Context) {
	resp, err := g.clients.Dispatch.AcceptTrip(c.Request.Context(), &dispatchpb.AcceptTripRequest{
		TripId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// DeclineTrip records that the caller (a driver) passed on an offer.
func (g *Gateway) DeclineTrip(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	if !bindOptionalJSON(c, &body) {
		return
	}
	if _, err := g.clients.Dispatch.DeclineTrip(c.Request.Context(), &dispatchpb.DeclineTripRequest{
		TripId: c.Param("id"),
		Reason: body.Reason,
	}); err != nil {
		writeGRPCError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// StartTrip moves an accepted trip to in_transit. Driver-only.
func (g *Gateway) StartTrip(c *gin.Context) {
	resp, err := g.clients.Dispatch.StartTrip(c.Request.Context(), &dispatchpb.StartTripRequest{
		TripId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CompleteTrip closes an in_transit trip. Driver-only.
func (g *Gateway) CompleteTrip(c *gin.Context) {
	resp, err := g.clients.Dispatch.CompleteTrip(c.Request.Context(), &dispatchpb.CompleteTripRequest{
		TripId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
