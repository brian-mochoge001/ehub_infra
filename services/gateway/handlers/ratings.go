package handlers

import (
	"net/http"
	"strings"

	dispatchpb "ehub/proto/dispatch"

	"github.com/gin-gonic/gin"
)

// RateTrip records the caller's rating of the other party on a completed ride.
// The body is `{"score":5,"kind":"compliment","comment":"..."}`; kind may be
// omitted and is derived from the score.
func (g *Gateway) RateTrip(c *gin.Context) {
	var req dispatchpb.RateTripRequest
	if !bindProto(c, &req) {
		return
	}
	req.TripId = c.Param("id")
	if !validScore(c, req.GetScore()) {
		return
	}
	resp, err := g.clients.Dispatch.RateTrip(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListTripRatings returns both sides' ratings on a ride the caller was party to.
func (g *Gateway) ListTripRatings(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListTripRatings(c.Request.Context(), &dispatchpb.ListTripRatingsRequest{
		TripId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// RateDelivery records the caller's rating of the other party on a delivery.
func (g *Gateway) RateDelivery(c *gin.Context) {
	var req dispatchpb.RateDeliveryRequest
	if !bindProto(c, &req) {
		return
	}
	req.DeliveryId = c.Param("id")
	if !validScore(c, req.GetScore()) {
		return
	}
	resp, err := g.clients.Dispatch.RateDelivery(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListDeliveryRatings returns both sides' ratings on a delivery. The customer,
// the courier, and the merchant's staff may read them.
func (g *Gateway) ListDeliveryRatings(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListDeliveryRatings(c.Request.Context(), &dispatchpb.ListDeliveryRatingsRequest{
		DeliveryId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetRatingSummary returns a person's reputation in one role
// (`?subject_user_id=...&subject_role=driver|customer`).
func (g *Gateway) GetRatingSummary(c *gin.Context) {
	subjectUserID := strings.TrimSpace(c.Query("subject_user_id"))
	subjectRole := strings.TrimSpace(c.Query("subject_role"))
	if subjectUserID == "" || subjectRole == "" {
		writeProblem(c, http.StatusBadRequest, "subject_user_id and subject_role are required")
		return
	}
	resp, err := g.clients.Dispatch.GetRatingSummary(c.Request.Context(), &dispatchpb.GetRatingSummaryRequest{
		SubjectUserId: subjectUserID,
		SubjectRole:   subjectRole,
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// validScore rejects an out-of-range score before it reaches the service, so the
// caller gets a clear 400 rather than a generic one.
func validScore(c *gin.Context, score int32) bool {
	if score < 1 || score > 5 {
		writeProblem(c, http.StatusBadRequest, "score must be between 1 and 5")
		return false
	}
	return true
}
