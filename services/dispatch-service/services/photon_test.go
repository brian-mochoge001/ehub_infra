package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhotonAutocompleteMapsFeaturesAndDetails(t *testing.T) {
	var query, country, latitude, longitude string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		query = request.URL.Query().Get("q")
		country = request.URL.Query().Get("countrycode")
		latitude = request.URL.Query().Get("lat")
		longitude = request.URL.Query().Get("lon")
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{
			"features": [{
				"type": "Feature",
				"properties": {
					"name": "Westgate Shopping Mall",
					"street": "Mwanzi Road",
					"housenumber": "3",
					"city": "Nairobi",
					"state": "Nairobi County",
					"country": "Kenya",
					"countrycode": "KE",
					"osm_key": "shop",
					"osm_value": "mall"
				},
				"geometry": {
					"type": "Point",
					"coordinates": [36.8025, -1.2634]
				}
			}]
		}`))
	}))
	defer server.Close()

	client := NewPhotonClientWithCountry(server.URL, "KE", server.Client())
	suggestions, err := client.Autocomplete(context.Background(), "Westgate",
		&Location{Latitude: -1.28, Longitude: 36.81}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(suggestions) != 1 {
		t.Fatalf("suggestions = %d, want 1", len(suggestions))
	}
	suggestion := suggestions[0]
	if suggestion.MainText != "Westgate Shopping Mall" ||
		suggestion.SecondaryText != "Nairobi, Nairobi County, Kenya" ||
		!strings.Contains(suggestion.Description, "Mwanzi Road") {
		t.Fatalf("suggestion = %#v", suggestion)
	}
	if query != "Westgate" || country != "KE" || latitude != "-1.28" || longitude != "36.81" {
		t.Fatalf("query params = %q/%q/%q/%q", query, country, latitude, longitude)
	}

	place, err := client.GetPlace(context.Background(), suggestion.PlaceID, "")
	if err != nil {
		t.Fatal(err)
	}
	if place.PlaceID != suggestion.PlaceID ||
		place.Name != "Westgate Shopping Mall" ||
		place.Latitude != -1.2634 ||
		place.Longitude != 36.8025 ||
		!strings.Contains(place.FormattedAddress, "Nairobi") {
		t.Fatalf("place = %#v", place)
	}
}

func TestPhotonRejectsShortQueryWithoutARequest(t *testing.T) {
	requested := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requested = true
	}))
	defer server.Close()

	client := NewPhotonClient(server.URL, server.Client())
	_, err := client.Autocomplete(context.Background(), "NY", nil, "")
	if !errors.Is(err, ErrQueryTooShort) {
		t.Fatalf("error = %v, want query too short", err)
	}
	if requested {
		t.Fatal("short query should not reach Photon")
	}
}

func TestPhotonRejectsPartialBias(t *testing.T) {
	client := NewPhotonClient("http://localhost:2322", nil)
	_, err := client.Autocomplete(context.Background(), "Westlands", &Location{Latitude: 91}, "")
	if !errors.Is(err, ErrInvalidBias) {
		t.Fatalf("error = %v, want invalid bias", err)
	}
}

func TestPhotonUpstreamFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client := NewPhotonClient(server.URL, server.Client())
	_, err := client.Autocomplete(context.Background(), "Westlands", nil, "")
	if !errors.Is(err, ErrPlacesUnavailable) {
		t.Fatalf("error = %v, want places unavailable", err)
	}
}

func TestPhotonGetPlaceRejectsUnknownToken(t *testing.T) {
	client := NewPhotonClient("http://localhost:2322", nil)
	_, err := client.GetPlace(context.Background(), "google-place-id", "")
	if !errors.Is(err, ErrPlaceNotFound) {
		t.Fatalf("error = %v, want place not found", err)
	}
}
