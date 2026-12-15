package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

type placesStub struct {
	query string
	bias  *services.Location
}

func (s *placesStub) Autocomplete(_ context.Context, query string, bias *services.Location, _ string) ([]services.PlaceSuggestion, error) {
	s.query, s.bias = query, bias
	return []services.PlaceSuggestion{{PlaceID: "p1", Description: "Westlands, Nairobi"}}, nil
}

func (s *placesStub) GetPlace(_ context.Context, id, _ string) (services.PlaceDetails, error) {
	return services.PlaceDetails{PlaceID: id, Latitude: -1.2, Longitude: 36.8}, nil
}

func TestPlacesAutocompleteRequiresThreeCharactersAndUsesGPSBias(t *testing.T) {
	gin.SetMode(gin.TestMode)
	places := &placesStub{}
	router := gin.New()
	router.GET("/autocomplete", NewPlacesHandler(places).Autocomplete)

	short := httptest.NewRecorder()
	router.ServeHTTP(short, httptest.NewRequest(http.MethodGet, "/autocomplete?q=NY", nil))
	if short.Code != http.StatusOK || places.query != "" {
		t.Fatalf("short query status/call = %d/%q", short.Code, places.query)
	}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/autocomplete?q=Westlands&lat=-1.2634&lng=36.8025", nil))
	if response.Code != http.StatusOK || places.query != "Westlands" || places.bias == nil {
		t.Fatalf("status/query/bias = %d/%q/%#v", response.Code, places.query, places.bias)
	}
	if places.bias.Latitude != -1.2634 || places.bias.Longitude != 36.8025 {
		t.Fatalf("bias = %#v", places.bias)
	}
}

func TestPlacesAutocompleteRejectsPartialBias(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/autocomplete", NewPlacesHandler(&placesStub{}).Autocomplete)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/autocomplete?q=Westlands&lat=-1.2", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}
