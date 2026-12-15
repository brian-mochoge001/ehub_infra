package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	photonPlacePrefix = "photon_"
	photonPlaceToken  = 1
	photonResultLimit = 10
)

// PhotonClient talks to a Photon geocoder. Photon's forward search returns
// GeoJSON features but has no stable "place details" endpoint, so the client
// encodes the selected feature into an opaque place token. GetPlace decodes
// that token locally, which keeps autocomplete and details consistent without
// a second provider or a shared cache.
type PhotonClient struct {
	searchURL   string
	httpClient  *http.Client
	countryCode string
}

type photonFeature struct {
	Properties struct {
		Name        string `json:"name"`
		Street      string `json:"street"`
		Housenumber string `json:"housenumber"`
		Postcode    string `json:"postcode"`
		City        string `json:"city"`
		District    string `json:"district"`
		County      string `json:"county"`
		State       string `json:"state"`
		Country     string `json:"country"`
		CountryCode string `json:"countrycode"`
		OSMKey      string `json:"osm_key"`
		OSMValue    string `json:"osm_value"`
		Type        string `json:"type"`
	} `json:"properties"`
	Geometry struct {
		Type        string    `json:"type"`
		Coordinates []float64 `json:"coordinates"`
	} `json:"geometry"`
}

type photonPlacePayload struct {
	Version   int     `json:"v"`
	Name      string  `json:"n"`
	Address   string  `json:"a"`
	Latitude  float64 `json:"lat"`
	Longitude float64 `json:"lng"`
}

// NewPhotonClient creates a client with the default country filter (KE).
func NewPhotonClient(baseURL string, httpClient *http.Client) *PhotonClient {
	return NewPhotonClientWithCountry(baseURL, "KE", httpClient)
}

// NewPhotonClientWithCountry creates a client. An empty countryCode means the
// Photon instance's own country filters apply.
func NewPhotonClientWithCountry(baseURL, countryCode string, httpClient *http.Client) *PhotonClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 2500 * time.Millisecond}
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "http://localhost:2322"
	}
	searchURL := baseURL
	if !strings.HasSuffix(searchURL, "/api") {
		searchURL += "/api"
	}
	return &PhotonClient{
		searchURL:   searchURL,
		httpClient:  httpClient,
		countryCode: strings.ToUpper(strings.TrimSpace(countryCode)),
	}
}

func (c *PhotonClient) Autocomplete(ctx context.Context, query string, bias *Location, _ string) ([]PlaceSuggestion, error) {
	query = strings.TrimSpace(query)
	if len([]rune(query)) < 3 {
		return nil, ErrQueryTooShort
	}
	if err := validatePlacesBias(bias); err != nil {
		return nil, err
	}

	parsedURL, err := url.Parse(c.searchURL)
	if err != nil {
		return nil, fmt.Errorf("create Photon search URL: %w", err)
	}
	values := parsedURL.Query()
	values.Set("q", query)
	values.Set("limit", strconv.Itoa(photonResultLimit))
	values.Set("lang", "en")
	if c.countryCode != "" {
		values.Set("countrycode", c.countryCode)
	}
	if bias != nil {
		values.Set("lat", strconv.FormatFloat(bias.Latitude, 'f', -1, 64))
		values.Set("lon", strconv.FormatFloat(bias.Longitude, 'f', -1, 64))
		values.Set("zoom", "12")
		values.Set("location_bias_scale", "0.4")
	}
	parsedURL.RawQuery = values.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create Photon search request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "ehub-dispatch/1.0")

	var response struct {
		Features []photonFeature `json:"features"`
	}
	if err := c.doJSON(request, &response); err != nil {
		return nil, err
	}

	suggestions := make([]PlaceSuggestion, 0, len(response.Features))
	for _, feature := range response.Features {
		details, mainText, secondaryText, description, ok := photonPlace(feature)
		if !ok {
			continue
		}
		suggestions = append(suggestions, PlaceSuggestion{
			PlaceID:       encodePhotonPlace(details),
			Description:   description,
			MainText:      mainText,
			SecondaryText: secondaryText,
		})
	}
	return suggestions, nil
}

// GetPlace decodes a token produced by Autocomplete. It does not call Photon:
// the selected feature already carries the name, address and coordinates.
func (c *PhotonClient) GetPlace(ctx context.Context, placeID, _ string) (PlaceDetails, error) {
	_ = ctx
	placeID = strings.TrimSpace(placeID)
	if placeID == "" {
		return PlaceDetails{}, ErrPlaceNotFound
	}
	details, err := decodePhotonPlace(placeID)
	if err != nil {
		return PlaceDetails{}, ErrPlaceNotFound
	}
	return details, nil
}

func photonPlace(feature photonFeature) (PlaceDetails, string, string, string, bool) {
	coordinates := feature.Geometry.Coordinates
	if len(coordinates) < 2 {
		return PlaceDetails{}, "", "", "", false
	}
	longitude, latitude := coordinates[0], coordinates[1]
	if latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180 {
		return PlaceDetails{}, "", "", "", false
	}

	properties := feature.Properties
	streetLine := joinNonEmpty(" ", properties.Housenumber, properties.Street)
	name := firstNonEmpty(properties.Name, streetLine, properties.OSMValue, properties.Type)
	if name == "" {
		return PlaceDetails{}, "", "", "", false
	}

	locality := joinNonEmpty(", ", properties.City, properties.District, properties.State, properties.Country)
	address := joinUnique(", ", name, streetLine, properties.City, properties.District, properties.State, properties.Postcode, properties.Country)
	secondary := joinUnique(", ", properties.City, properties.District, properties.State, properties.Postcode, properties.Country)
	if secondary == "" {
		secondary = locality
	}
	description := address
	if description == "" {
		description = name
	}

	return PlaceDetails{
		Name:             name,
		FormattedAddress: address,
		Latitude:         latitude,
		Longitude:        longitude,
	}, name, secondary, description, true
}

func encodePhotonPlace(details PlaceDetails) string {
	payload, err := json.Marshal(photonPlacePayload{
		Version:   photonPlaceToken,
		Name:      details.Name,
		Address:   details.FormattedAddress,
		Latitude:  details.Latitude,
		Longitude: details.Longitude,
	})
	if err != nil {
		return ""
	}
	return photonPlacePrefix + base64.RawURLEncoding.EncodeToString(payload)
}

func decodePhotonPlace(placeID string) (PlaceDetails, error) {
	if !strings.HasPrefix(placeID, photonPlacePrefix) || len(placeID) > 4096 {
		return PlaceDetails{}, ErrPlaceNotFound
	}
	encoded := strings.TrimPrefix(placeID, photonPlacePrefix)
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return PlaceDetails{}, ErrPlaceNotFound
	}
	var payload photonPlacePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return PlaceDetails{}, ErrPlaceNotFound
	}
	if payload.Version != photonPlaceToken ||
		payload.Name == "" ||
		payload.Latitude < -90 || payload.Latitude > 90 ||
		payload.Longitude < -180 || payload.Longitude > 180 {
		return PlaceDetails{}, ErrPlaceNotFound
	}
	return PlaceDetails{
		PlaceID:          placeID,
		Name:             payload.Name,
		FormattedAddress: payload.Address,
		Latitude:         payload.Latitude,
		Longitude:        payload.Longitude,
	}, nil
}

func (c *PhotonClient) doJSON(request *http.Request, target any) error {
	response, err := c.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPlacesUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return fmt.Errorf("%w: upstream status %d", ErrPlacesUnavailable, response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(target); err != nil {
		return fmt.Errorf("decode Photon response: %w", err)
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func joinNonEmpty(separator string, values ...string) string {
	nonEmpty := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			nonEmpty = append(nonEmpty, value)
		}
	}
	return strings.Join(nonEmpty, separator)
}

// joinUnique joins non-empty values while dropping duplicates. Photon often
// returns the same text as both name and street (or city and district), and a
// description like "Nairobi, Nairobi" is worse than no second line at all.
func joinUnique(separator string, values ...string) string {
	unique := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		unique = append(unique, value)
	}
	return strings.Join(unique, separator)
}

var _ PlacesSearch = (*PhotonClient)(nil)
