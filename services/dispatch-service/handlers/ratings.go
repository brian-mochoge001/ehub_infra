package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

// ServiceRatings is satisfied by services.RatingService.
type ServiceRatings interface {
	RateTrip(ctx context.Context, authorUserID, tripID string, rating services.NewRating) (services.Rating, services.RatingSummary, error)
	RateDelivery(ctx context.Context, authorUserID, deliveryID string, rating services.NewRating) (services.Rating, services.RatingSummary, error)
	ListTripRatings(ctx context.Context, callerID, tripID string) ([]services.Rating, error)
	ListDeliveryRatings(ctx context.Context, callerID, deliveryID string) ([]services.Rating, error)
	RatingSummary(ctx context.Context, subjectUserID, subjectRole string) (services.RatingSummary, error)
}

// RatingsHandler serves ratings, complaints and compliments over HTTP. The
// gateway is the normal path to these operations, so this mirrors its behaviour
// for direct callers.
type RatingsHandler struct{ ratings ServiceRatings }

func NewRatingsHandler(ratings ServiceRatings) *RatingsHandler {
	return &RatingsHandler{ratings: ratings}
}

type rateRequest struct {
	Score   int    `json:"score"`
	Kind    string `json:"kind"`
	Comment string `json:"comment"`
}

// RateTrip records the caller's rating of the other party on a completed ride.
func (h *RatingsHandler) RateTrip(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	request, ok := bindRate(c)
	if !ok {
		return
	}
	rating, summary, err := h.ratings.RateTrip(c.Request.Context(), userID, c.Param("tripID"), request)
	if err != nil {
		writeRatingError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"rating": ratingJSON(rating), "summary": ratingSummaryJSON(summary)})
}

// ListTripRatings returns both sides' ratings on a ride.
func (h *RatingsHandler) ListTripRatings(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	ratings, err := h.ratings.ListTripRatings(c.Request.Context(), userID, c.Param("tripID"))
	if err != nil {
		writeRatingError(c, err)
		return
	}
	c.JSON(http.StatusOK, ratingsJSON(ratings))
}

// RateDelivery records the caller's rating of the other party on a delivery.
func (h *RatingsHandler) RateDelivery(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	request, ok := bindRate(c)
	if !ok {
		return
	}
	rating, summary, err := h.ratings.RateDelivery(c.Request.Context(), userID, c.Param("deliveryID"), request)
	if err != nil {
		writeRatingError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"rating": ratingJSON(rating), "summary": ratingSummaryJSON(summary)})
}

// ListDeliveryRatings returns both sides' ratings on a delivery.
func (h *RatingsHandler) ListDeliveryRatings(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	ratings, err := h.ratings.ListDeliveryRatings(c.Request.Context(), userID, c.Param("deliveryID"))
	if err != nil {
		writeRatingError(c, err)
		return
	}
	c.JSON(http.StatusOK, ratingsJSON(ratings))
}

// Summary returns a person's reputation in one role.
func (h *RatingsHandler) Summary(c *gin.Context) {
	if _, ok := sessionUserID(c); !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	summary, err := h.ratings.RatingSummary(
		c.Request.Context(),
		strings.TrimSpace(c.Query("subject_user_id")),
		strings.TrimSpace(c.Query("subject_role")),
	)
	if err != nil {
		writeRatingError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"summary": ratingSummaryJSON(summary)})
}

// bindRate parses the rating body, writing a 400 on malformed input.
func bindRate(c *gin.Context) (services.NewRating, bool) {
	var request rateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid rating"})
		return services.NewRating{}, false
	}
	return services.NewRating{Score: request.Score, Kind: request.Kind, Comment: request.Comment}, true
}

// writeRatingError mirrors grpcserver.ratingError. A bad score or kind is the
// caller's mistake (400); a job the caller was not part of is a 404 so the
// endpoint cannot probe ids; an unfinished job is a conflict.
func writeRatingError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrRatingInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrRatingNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "rating target not found"})
	case errors.Is(err, services.ErrRatingState):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rating request failed"})
	}
}

func ratingsJSON(ratings []services.Rating) []gin.H {
	out := make([]gin.H, 0, len(ratings))
	for _, rating := range ratings {
		out = append(out, ratingJSON(rating))
	}
	return out
}

func ratingJSON(rating services.Rating) gin.H {
	return gin.H{
		"id":              rating.ID,
		"service":         rating.Service,
		"reference_id":    rating.ReferenceID,
		"order_id":        rating.OrderID,
		"author_user_id":  rating.AuthorUserID,
		"subject_user_id": rating.SubjectUserID,
		"subject_role":    rating.SubjectRole,
		"score":           rating.Score,
		"kind":            rating.Kind,
		"comment":         rating.Comment,
		"created_at":      rating.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":      rating.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func ratingSummaryJSON(summary services.RatingSummary) gin.H {
	return gin.H{
		"subject_user_id": summary.SubjectUserID,
		"subject_role":    summary.SubjectRole,
		"count":           summary.Count,
		"average_score":   summary.AverageScore,
		"complaints":      summary.Complaints,
		"compliments":     summary.Compliments,
		"neutrals":        summary.Neutrals,
	}
}
