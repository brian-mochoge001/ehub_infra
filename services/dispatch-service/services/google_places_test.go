package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAutocompleteAppliesLocationBiasAndMapsPredictions(t *testing.T) {
	var received map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		if r.Header.Get("X-Goog-Api-Key") != "test-key" {
			t.Errorf("API key header missing")
		}
		if !strings.Contains(r.Header.Get("X-Goog-FieldMask"), "placePrediction.placeId") {
			t.Errorf("field mask = %q", r.Header.Get("X-Goog-FieldMask"))
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"suggestions":[{"placePrediction":{"placeId":"place-1","text":{"text":"Westlands, Nairobi"},"structuredFormat":{"mainText":{"text":"Westlands"},"secondaryText":{"text":"Nairobi"}}}}]}`))
	}))
	defer server.Close()

	client := NewGooglePlacesClient("test-key", server.Client())
	client.autocompleteURL = server.URL
	suggestions, err := client.Autocomplete(context.Background(), "Westlands", &Location{Latitude: -1.2634, Longitude: 36.8025}, "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(suggestions) != 1 || suggestions[0].PlaceID != "place-1" || suggestions[0].MainText != "Westlands" {
		t.Fatalf("suggestions = %#v", suggestions)
	}
	if received["input"] != "Westlands" || received["sessionToken"] != "session-1" || received["includedRegionCodes"] == nil {
		t.Fatalf("request body = %#v", received)
	}
	bias := received["locationBias"].(map[string]any)["circle"].(map[string]any)
	if bias["radius"] != float64(50000) {
		t.Fatalf("bias radius = %#v", bias["radius"])
	}
}

func TestAutocompleteRejectsShortQueryWithoutCallingProvider(t *testing.T) {
	client := NewGooglePlacesClient("test-key", nil)
	if _, err := client.Autocomplete(context.Background(), "  NY ", nil, ""); err != ErrQueryTooShort {
		t.Fatalf("error = %v, want ErrQueryTooShort", err)
	}
}

func TestGetPlaceMapsCoordinates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/places/place-123" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("sessionToken") != "session-2" {
			t.Errorf("session token missing")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"place-123","displayName":{"text":"Nairobi CBD"},"formattedAddress":"Nairobi, Kenya","location":{"latitude":-1.2864,"longitude":36.8172}}`))
	}))
	defer server.Close()

	client := NewGooglePlacesClient("test-key", server.Client())
	client.detailsURL = server.URL + "/places/"
	place, err := client.GetPlace(context.Background(), "place-123", "session-2")
	if err != nil {
		t.Fatal(err)
	}
	if place.PlaceID != "place-123" || place.Name != "Nairobi CBD" || place.Latitude != -1.2864 {
		t.Fatalf("place = %#v", place)
	}
}
