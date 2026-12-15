package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	placesAutocompleteURL = "https://places.googleapis.com/v1/places:autocomplete"
	placesDetailsURL      = "https://places.googleapis.com/v1/places/"
	placesFieldMask       = "suggestions.placePrediction.placeId,suggestions.placePrediction.text.text,suggestions.placePrediction.structuredFormat.mainText.text,suggestions.placePrediction.structuredFormat.secondaryText.text"
	placeDetailsFieldMask = "id,displayName,formattedAddress,location"
	placesBiasRadius      = 50000
)

var (
	ErrPlacesUnavailable = errors.New("places provider is unavailable")
	ErrQueryTooShort     = errors.New("query must contain at least 3 characters")
	ErrInvalidBias       = errors.New("latitude and longitude must be valid and provided together")
	ErrPlaceNotFound     = errors.New("place not found")
)

type PlaceSuggestion struct {
	PlaceID       string `json:"place_id"`
	Description   string `json:"description"`
	MainText      string `json:"main_text"`
	SecondaryText string `json:"secondary_text"`
}

type PlaceDetails struct {
	PlaceID          string  `json:"place_id"`
	Name             string  `json:"name"`
	FormattedAddress string  `json:"formatted_address"`
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
}

type PlacesSearch interface {
	Autocomplete(context.Context, string, *Location, string) ([]PlaceSuggestion, error)
	GetPlace(context.Context, string, string) (PlaceDetails, error)
}

type GooglePlacesClient struct {
	apiKey          string
	httpClient      *http.Client
	autocompleteURL string
	detailsURL      string
}

func NewGooglePlacesClient(apiKey string, httpClient *http.Client) *GooglePlacesClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 2500 * time.Millisecond}
	}
	return &GooglePlacesClient{
		apiKey:          apiKey,
		httpClient:      httpClient,
		autocompleteURL: placesAutocompleteURL,
		detailsURL:      placesDetailsURL,
	}
}

func (c *GooglePlacesClient) Autocomplete(ctx context.Context, query string, bias *Location, sessionToken string) ([]PlaceSuggestion, error) {
	query = strings.TrimSpace(query)
	if len([]rune(query)) < 3 {
		return nil, ErrQueryTooShort
	}
	if c.apiKey == "" {
		return nil, ErrPlacesUnavailable
	}
	if err := validatePlacesBias(bias); err != nil {
		return nil, err
	}

	payload := map[string]any{
		"input":               query,
		"includedRegionCodes": []string{"ke"},
		"languageCode":        "en",
	}
	if bias != nil {
		payload["locationBias"] = map[string]any{
			"circle": map[string]any{
				"center": map[string]float64{"latitude": bias.Latitude, "longitude": bias.Longitude},
				"radius": placesBiasRadius,
			},
		}
	}
	if sessionToken != "" {
		payload["sessionToken"] = sessionToken
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode places query: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.autocompleteURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create places query: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Goog-Api-Key", c.apiKey)
	request.Header.Set("X-Goog-FieldMask", placesFieldMask)

	var response struct {
		Suggestions []struct {
			Prediction struct {
				PlaceID string `json:"placeId"`
				Text    struct {
					Text string `json:"text"`
				} `json:"text"`
				StructuredFormat struct {
					MainText struct {
						Text string `json:"text"`
					} `json:"mainText"`
					SecondaryText struct {
						Text string `json:"text"`
					} `json:"secondaryText"`
				} `json:"structuredFormat"`
			} `json:"placePrediction"`
		} `json:"suggestions"`
	}
	if err := c.doJSON(request, &response); err != nil {
		return nil, err
	}
	results := make([]PlaceSuggestion, 0, len(response.Suggestions))
	for _, suggestion := range response.Suggestions {
		prediction := suggestion.Prediction
		if prediction.PlaceID == "" || prediction.Text.Text == "" {
			continue
		}
		results = append(results, PlaceSuggestion{
			PlaceID:       prediction.PlaceID,
			Description:   prediction.Text.Text,
			MainText:      prediction.StructuredFormat.MainText.Text,
			SecondaryText: prediction.StructuredFormat.SecondaryText.Text,
		})
	}
	return results, nil
}

func (c *GooglePlacesClient) GetPlace(ctx context.Context, placeID, sessionToken string) (PlaceDetails, error) {
	placeID = strings.TrimSpace(placeID)
	if placeID == "" || c.apiKey == "" {
		if c.apiKey == "" {
			return PlaceDetails{}, ErrPlacesUnavailable
		}
		return PlaceDetails{}, ErrPlaceNotFound
	}
	parsedURL, err := url.Parse(c.detailsURL + url.PathEscape(placeID))
	if err != nil {
		return PlaceDetails{}, fmt.Errorf("create place details URL: %w", err)
	}
	if sessionToken != "" {
		query := parsedURL.Query()
		query.Set("sessionToken", sessionToken)
		parsedURL.RawQuery = query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return PlaceDetails{}, fmt.Errorf("create place details request: %w", err)
	}
	request.Header.Set("X-Goog-Api-Key", c.apiKey)
	request.Header.Set("X-Goog-FieldMask", placeDetailsFieldMask)
	var response struct {
		ID          string `json:"id"`
		DisplayName struct {
			Text string `json:"text"`
		} `json:"displayName"`
		FormattedAddress string `json:"formattedAddress"`
		Location         struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"location"`
	}
	if err := c.doJSON(request, &response); err != nil {
		return PlaceDetails{}, err
	}
	if response.ID == "" || response.Location.Latitude < -90 || response.Location.Latitude > 90 || response.Location.Longitude < -180 || response.Location.Longitude > 180 {
		return PlaceDetails{}, ErrPlaceNotFound
	}
	return PlaceDetails{
		PlaceID:          response.ID,
		Name:             response.DisplayName.Text,
		FormattedAddress: response.FormattedAddress,
		Latitude:         response.Location.Latitude,
		Longitude:        response.Location.Longitude,
	}, nil
}

func validatePlacesBias(bias *Location) error {
	if bias == nil {
		return nil
	}
	if bias.Latitude < -90 || bias.Latitude > 90 || bias.Longitude < -180 || bias.Longitude > 180 {
		return ErrInvalidBias
	}
	return nil
}

func (c *GooglePlacesClient) doJSON(request *http.Request, target any) error {
	response, err := c.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPlacesUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		if response.StatusCode == http.StatusNotFound {
			return ErrPlaceNotFound
		}
		return fmt.Errorf("%w: upstream status %d", ErrPlacesUnavailable, response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(target); err != nil {
		return fmt.Errorf("decode places response: %w", err)
	}
	return nil
}
