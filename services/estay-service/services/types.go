package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

// Domain errors. The gRPC/HTTP transports map these to status codes; callers
// should wrap them with %w so the cause stays available to logs.
var (
	ErrInvalidInput       = errors.New("invalid estay request")
	ErrNotFound           = errors.New("estay record not found")
	ErrForbidden          = errors.New("not allowed to access this estay record")
	ErrConflict           = errors.New("estay state conflict")
	ErrPaymentUnavailable = errors.New("wallet payment is unavailable")
	ErrInsufficientFunds  = errors.New("insufficient wallet funds")
	ErrPaymentRejected    = errors.New("wallet payment was rejected")
	ErrPaymentExpired     = errors.New("the booking payment window has expired")
	// ErrNotApproved means the host's vendor store exists but is not yet
	// approved for the eStay capability. It is a policy gate, not a transient
	// failure, so callers should show the message to the host.
	ErrNotApproved = errors.New("estay host is not approved to publish")
)

const (
	ListingStatusDraft     = "draft"
	ListingStatusPublished = "published"
	ListingStatusPaused    = "paused"
	ListingStatusArchived  = "archived"

	BookingStatusPending   = "pending"
	BookingStatusConfirmed = "confirmed"
	BookingStatusDeclined  = "declined"
	BookingStatusCancelled = "cancelled"
	BookingStatusCompleted = "completed"
	BookingStatusExpired   = "expired"
	PaymentStatusUnpaid    = "unpaid"
	PaymentStatusPaid      = "paid"

	CalendarKindBlocked = "blocked"
	CalendarKindBooked  = "booked"
)

var validListingStatuses = map[string]bool{
	ListingStatusDraft:     true,
	ListingStatusPublished: true,
	ListingStatusPaused:    true,
	ListingStatusArchived:  true,
}

var validBookingStatuses = map[string]bool{
	BookingStatusPending:   true,
	BookingStatusConfirmed: true,
	BookingStatusDeclined:  true,
	BookingStatusCancelled: true,
	BookingStatusCompleted: true,
	BookingStatusExpired:   true,
}

var validPropertyTypes = map[string]bool{
	"apartment":  true,
	"house":      true,
	"villa":      true,
	"cabin":      true,
	"cottage":    true,
	"guesthouse": true,
	"hotel":      true,
	"lodge":      true,
	"loft":       true,
	"studio":     true,
}

// HostProfile is the public host identity stored by estay. It is deliberately
// independent of auth-service: the user id comes from the session token, while
// the display name and bio are estay's own data.
type HostProfile struct {
	UserID      string    `json:"user_id"`
	DisplayName string    `json:"display_name"`
	Bio         string    `json:"bio"`
	MerchantID  string    `json:"merchant_id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Amenity struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Category string `json:"category"`
}

type Photo struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Caption   string `json:"caption"`
	SortOrder int    `json:"sort_order"`
	IsCover   bool   `json:"is_cover"`
}

type Listing struct {
	ID           string     `json:"id"`
	HostID       string     `json:"host_id"`
	HostName     string     `json:"host_name"`
	Title        string     `json:"title"`
	Summary      string     `json:"summary"`
	Description  string     `json:"description"`
	PropertyType string     `json:"property_type"`
	AddressLine1 string     `json:"address_line1"`
	AddressLine2 string     `json:"address_line2"`
	City         string     `json:"city"`
	Region       string     `json:"region"`
	Country      string     `json:"country"`
	PostalCode   string     `json:"postal_code"`
	Latitude     float64    `json:"latitude"`
	Longitude    float64    `json:"longitude"`
	MaxGuests    int        `json:"max_guests"`
	Bedrooms     int        `json:"bedrooms"`
	Beds         int        `json:"beds"`
	Bathrooms    float64    `json:"bathrooms"`
	NightlyPrice float64    `json:"nightly_price"`
	CleaningFee  float64    `json:"cleaning_fee"`
	Currency     string     `json:"currency"`
	MinNights    int        `json:"min_nights"`
	MaxNights    int        `json:"max_nights"`
	InstantBook  bool       `json:"instant_book"`
	Status       string     `json:"status"`
	Rating       float64    `json:"rating"`
	ReviewCount  int        `json:"review_count"`
	DistanceKm   float64    `json:"distance_km"`
	PublishedAt  *time.Time `json:"published_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	Amenities    []Amenity  `json:"amenities"`
	Photos       []Photo    `json:"photos"`
}

type ListingInput struct {
	Title        string
	Summary      string
	Description  string
	PropertyType string
	AddressLine1 string
	AddressLine2 string
	City         string
	Region       string
	Country      string
	PostalCode   string
	Latitude     float64
	Longitude    float64
	MaxGuests    int
	Bedrooms     int
	Beds         int
	Bathrooms    float64
	NightlyPrice float64
	CleaningFee  float64
	MinNights    int
	MaxNights    int
	InstantBook  bool
}

// ListingFilter is the public search surface. CheckIn/CheckOut are optional
// and must be supplied together.
type ListingFilter struct {
	Query        string
	City         string
	Country      string
	PropertyType string
	HostID       string
	AmenityKeys  []string
	Guests       int
	Bedrooms     int
	Beds         int
	Bathrooms    float64
	MinPrice     float64
	MaxPrice     float64
	CheckIn      string
	CheckOut     string
	InstantBook  bool
	Latitude     float64
	Longitude    float64
	RadiusKm     float64
	Sort         string
	Limit        int
	Offset       int
}

// BookingQuote is the server-priced preview returned before a guest commits.
// It deliberately mirrors the money fields written to estay.bookings.
type BookingQuote struct {
	ListingID    string  `json:"listing_id"`
	CheckIn      string  `json:"check_in"`
	CheckOut     string  `json:"check_out"`
	Guests       int     `json:"guests"`
	Nights       int     `json:"nights"`
	NightlyPrice float64 `json:"nightly_price"`
	Subtotal     float64 `json:"subtotal"`
	CleaningFee  float64 `json:"cleaning_fee"`
	ServiceFee   float64 `json:"service_fee"`
	TotalAmount  float64 `json:"total_amount"`
	Currency     string  `json:"currency"`
	MinNights    int     `json:"min_nights"`
	MaxNights    int     `json:"max_nights"`
	Available    bool    `json:"available"`
	Reason       string  `json:"reason"`
}

type CalendarBlock struct {
	ID        string `json:"id"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Kind      string `json:"kind"`
	Note      string `json:"note"`
}

type Booking struct {
	ID                   string     `json:"id"`
	ListingID            string     `json:"listing_id"`
	ListingTitle         string     `json:"listing_title"`
	City                 string     `json:"city"`
	HostID               string     `json:"host_id"`
	HostName             string     `json:"host_name"`
	GuestUserID          string     `json:"guest_user_id"`
	CheckIn              time.Time  `json:"check_in"`
	CheckOut             time.Time  `json:"check_out"`
	Guests               int        `json:"guests"`
	Nights               int        `json:"nights"`
	NightlyPrice         float64    `json:"nightly_price"`
	Subtotal             float64    `json:"subtotal"`
	CleaningFee          float64    `json:"cleaning_fee"`
	ServiceFee           float64    `json:"service_fee"`
	TotalAmount          float64    `json:"total_amount"`
	Currency             string     `json:"currency"`
	Status               string     `json:"status"`
	GuestNote            string     `json:"guest_note"`
	HostNote             string     `json:"host_note"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
	PaymentStatus        string     `json:"payment_status"`
	PaymentTransactionID string     `json:"payment_transaction_id"`
	PaidAt               *time.Time `json:"paid_at,omitempty"`
	PaymentExpiresAt     *time.Time `json:"payment_expires_at,omitempty"`
}

type PaymentSource interface {
	Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (string, error)
}

// Normalize validates and trims a listing input. Drafts still need a title and
// a positive nightly price; publishing additionally requires a full address
// and at least one photo.
func (in ListingInput) Normalize() (ListingInput, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Summary = strings.TrimSpace(in.Summary)
	in.Description = strings.TrimSpace(in.Description)
	in.PropertyType = strings.ToLower(strings.TrimSpace(in.PropertyType))
	in.AddressLine1 = strings.TrimSpace(in.AddressLine1)
	in.AddressLine2 = strings.TrimSpace(in.AddressLine2)
	in.City = strings.TrimSpace(in.City)
	in.Region = strings.TrimSpace(in.Region)
	in.Country = strings.TrimSpace(in.Country)
	in.PostalCode = strings.TrimSpace(in.PostalCode)

	if len(in.Title) < 5 || len(in.Title) > 160 {
		return in, invalid("title must be between 5 and 160 characters")
	}
	if len(in.Summary) > 500 {
		return in, invalid("summary must be at most 500 characters")
	}
	if len(in.Description) > 5000 {
		return in, invalid("description must be at most 5000 characters")
	}
	if in.PropertyType == "" {
		in.PropertyType = "apartment"
	}
	if !validPropertyTypes[in.PropertyType] {
		return in, invalid("unknown property type")
	}
	if len(in.AddressLine1) > 200 || len(in.AddressLine2) > 200 ||
		len(in.City) > 100 || len(in.Region) > 100 ||
		len(in.Country) > 100 || len(in.PostalCode) > 32 {
		return in, invalid("address field is too long")
	}
	if in.Country == "" {
		in.Country = "Kenya"
	}
	if in.Latitude < -90 || in.Latitude > 90 || in.Longitude < -180 || in.Longitude > 180 {
		return in, invalid("latitude/longitude are out of range")
	}
	if in.MaxGuests < 1 || in.MaxGuests > 50 {
		return in, invalid("max_guests must be between 1 and 50")
	}
	if in.Bedrooms < 0 || in.Bedrooms > 50 {
		return in, invalid("bedrooms must be between 0 and 50")
	}
	if in.Beds < 1 || in.Beds > 100 {
		return in, invalid("beds must be between 1 and 100")
	}
	if in.Bathrooms < 0 || in.Bathrooms > 50 {
		return in, invalid("bathrooms must be between 0 and 50")
	}
	if in.NightlyPrice <= 0 || in.NightlyPrice > 10_000_000 {
		return in, invalid("nightly_price must be greater than zero")
	}
	if in.CleaningFee < 0 || in.CleaningFee > 10_000_000 {
		return in, invalid("cleaning_fee cannot be negative")
	}
	in.NightlyPrice = roundMoney(in.NightlyPrice)
	in.CleaningFee = roundMoney(in.CleaningFee)
	if in.MinNights <= 0 {
		in.MinNights = 1
	}
	if in.MaxNights <= 0 {
		in.MaxNights = 365
	}
	if in.MinNights > 365 || in.MaxNights > 365 || in.MaxNights < in.MinNights {
		return in, invalid("night limits must be between 1 and 365, with max_nights >= min_nights")
	}
	return in, nil
}

// ReadyToPublish checks the fields that are allowed to be incomplete while a
// listing is a draft.
func (in ListingInput) ReadyToPublish(photoCount int) error {
	if strings.TrimSpace(in.AddressLine1) == "" || strings.TrimSpace(in.City) == "" {
		return invalid("a street address and city are required before publishing")
	}
	if in.Latitude == 0 && in.Longitude == 0 {
		return invalid("map coordinates are required before publishing")
	}
	if in.NightlyPrice <= 0 {
		return invalid("a nightly price is required before publishing")
	}
	if photoCount < 1 {
		return invalid("at least one photo is required before publishing")
	}
	return nil
}

func validListingStatus(status string) bool {
	return validListingStatuses[status]
}

func validBookingStatus(status string) bool {
	return validBookingStatuses[status]
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

func parseDate(value, field string) (time.Time, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return time.Time{}, invalid("%s is required", field)
	}
	parsed, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return time.Time{}, invalid("%s must be YYYY-MM-DD", field)
	}
	return parsed, nil
}

// parseStayRange validates a check-in/check-out pair and returns the number of
// nights. The range is half-open: a check-out on the 5th frees the 5th.
func parseStayRange(checkInRaw, checkOutRaw string) (time.Time, time.Time, int, error) {
	checkIn, err := parseDate(checkInRaw, "check_in")
	if err != nil {
		return time.Time{}, time.Time{}, 0, err
	}
	checkOut, err := parseDate(checkOutRaw, "check_out")
	if err != nil {
		return time.Time{}, time.Time{}, 0, err
	}
	if !checkOut.After(checkIn) {
		return time.Time{}, time.Time{}, 0, invalid("check_out must be after check_in")
	}
	nights := int(checkOut.Sub(checkIn).Hours() / 24)
	if nights > 365 {
		return time.Time{}, time.Time{}, 0, invalid("a stay cannot exceed 365 nights")
	}
	return checkIn, checkOut, nights, nil
}

func normalizePhotoURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", invalid("photo url is required")
	}
	if len(raw) > 2048 {
		return "", invalid("photo url is too long")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", invalid("photo url must be an absolute http(s) URL")
	}
	return raw, nil
}

func todayUTC() time.Time {
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func formatDate(value time.Time) string {
	return value.Format("2006-01-02")
}

func formatTimestamp(value time.Time) string {
	return value.UTC().Format(time.RFC3339)
}

// haversineKm returns the great-circle distance between two points. It is used
// for distance-ranked public search; the SQL radius filter uses the same
// formula so the list and the filter agree.
func haversineKm(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusKm = 6371.0088
	toRadians := func(degrees float64) float64 { return degrees * math.Pi / 180 }
	dLat := toRadians(lat2 - lat1)
	dLng := toRadians(lng2 - lng1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(toRadians(lat1))*math.Cos(toRadians(lat2))*
			math.Sin(dLng/2)*math.Sin(dLng/2)
	return earthRadiusKm * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}
