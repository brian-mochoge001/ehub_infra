package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

// ratingsStub records what the handler forwards and returns a canned result, so
// the transport can be tested without a database.
type ratingsStub struct {
	authorID, referenceID      string
	subjectUserID, subjectRole string
	input                      services.NewRating
	rating                     services.Rating
	summary                    services.RatingSummary
	list                       []services.Rating
	err                        error
}

func (s *ratingsStub) RateTrip(_ context.Context, authorUserID, tripID string, rating services.NewRating) (services.Rating, services.RatingSummary, error) {
	s.authorID, s.referenceID, s.input = authorUserID, tripID, rating
	return s.rating, s.summary, s.err
}

func (s *ratingsStub) RateDelivery(_ context.Context, authorUserID, deliveryID string, rating services.NewRating) (services.Rating, services.RatingSummary, error) {
	s.authorID, s.referenceID, s.input = authorUserID, deliveryID, rating
	return s.rating, s.summary, s.err
}

func (s *ratingsStub) ListTripRatings(_ context.Context, callerID, tripID string) ([]services.Rating, error) {
	s.authorID, s.referenceID = callerID, tripID
	return s.list, s.err
}

func (s *ratingsStub) ListDeliveryRatings(_ context.Context, callerID, deliveryID string) ([]services.Rating, error) {
	s.authorID, s.referenceID = callerID, deliveryID
	return s.list, s.err
}

func (s *ratingsStub) RatingSummary(_ context.Context, subjectUserID, subjectRole string) (services.RatingSummary, error) {
	s.subjectUserID, s.subjectRole = subjectUserID, subjectRole
	return s.summary, s.err
}

func TestRateTripForwardsTheScoreAndSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &ratingsStub{
		rating:  services.Rating{ID: "rating-1", Service: "ride", Score: 5, Kind: "compliment"},
		summary: services.RatingSummary{SubjectUserID: "driver-1", SubjectRole: "driver", Count: 1, AverageScore: 5, Compliments: 1},
	}
	router := gin.New()
	router.POST("/trips/:tripID/rating", RequireSession(dispatchTestSecret), NewRatingsHandler(stub).RateTrip)

	request := httptest.NewRequest(http.MethodPost, "/trips/trip-1/rating",
		strings.NewReader(`{"score":5,"kind":"compliment","comment":"great ride"}`))
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "rider-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if stub.authorID != "rider-1" || stub.referenceID != "trip-1" {
		t.Fatalf("author/trip = %q/%q, want rider-1/trip-1", stub.authorID, stub.referenceID)
	}
	if stub.input.Score != 5 || stub.input.Kind != "compliment" || stub.input.Comment != "great ride" {
		t.Fatalf("rating = %+v, want the forwarded body", stub.input)
	}
	if !strings.Contains(response.Body.String(), `"average_score":5`) {
		t.Fatalf("body = %s, want the refreshed summary", response.Body.String())
	}
}

func TestRateDeliveryRejectsABadRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/deliveries/:deliveryID/rating", RequireSession(dispatchTestSecret), NewRatingsHandler(&ratingsStub{}).RateDelivery)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/rating",
		strings.NewReader(`{"score":"not a number"}`))
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "customer-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 body=%s", response.Code, response.Body.String())
	}
}

func TestRatingErrorsMapToHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"invalid score", services.ErrRatingInvalid, http.StatusBadRequest},
		{"not a party", services.ErrRatingNotFound, http.StatusNotFound},
		{"unfinished job", services.ErrRatingState, http.StatusConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.POST("/trips/:tripID/rating", RequireSession(dispatchTestSecret), NewRatingsHandler(&ratingsStub{err: tc.err}).RateTrip)
			request := httptest.NewRequest(http.MethodPost, "/trips/trip-1/rating", strings.NewReader(`{"score":4}`))
			request.Header.Set("Authorization", "Bearer "+signedSession(t, "rider-1", []string{"user"}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("status = %d, want %d body=%s", response.Code, tc.want, response.Body.String())
			}
		})
	}
}

func TestListDeliveryRatingsForwardsTheSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &ratingsStub{list: []services.Rating{{ID: "rating-1", Service: "delivery", Score: 4, Kind: "compliment"}}}
	router := gin.New()
	router.GET("/deliveries/:deliveryID/ratings", RequireSession(dispatchTestSecret), NewRatingsHandler(stub).ListDeliveryRatings)
	request := httptest.NewRequest(http.MethodGet, "/deliveries/delivery-1/ratings", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "customer-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.authorID != "customer-1" || stub.referenceID != "delivery-1" {
		t.Fatalf("status/caller/delivery = %d/%q/%q body=%s", response.Code, stub.authorID, stub.referenceID, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"kind":"compliment"`) {
		t.Fatalf("body = %s, want the stored rating", response.Body.String())
	}
}

func TestSummaryParsesTheSubjectQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &ratingsStub{summary: services.RatingSummary{SubjectUserID: "driver-1", SubjectRole: "driver", Count: 2, AverageScore: 3.5}}
	router := gin.New()
	router.GET("/ratings/summary", RequireSession(dispatchTestSecret), NewRatingsHandler(stub).Summary)
	request := httptest.NewRequest(http.MethodGet, "/ratings/summary?subject_user_id=driver-1&subject_role=driver", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "rider-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.subjectUserID != "driver-1" || stub.subjectRole != "driver" {
		t.Fatalf("status/subject = %d/%q/%q body=%s", response.Code, stub.subjectUserID, stub.subjectRole, response.Body.String())
	}
}

func TestRatingsRequireASession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/trips/:tripID/rating", RequireSession(dispatchTestSecret), NewRatingsHandler(&ratingsStub{}).RateTrip)
	request := httptest.NewRequest(http.MethodPost, "/trips/trip-1/rating", strings.NewReader(`{"score":4}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
}
