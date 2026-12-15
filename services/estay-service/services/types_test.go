package services

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

func validListingInput() ListingInput {
	return ListingInput{
		Title:        "Nairobi Garden Cottage",
		Summary:      "Quiet cottage with a garden",
		Description:  "A calm two-bedroom cottage near Karura Forest.",
		PropertyType: "cottage",
		AddressLine1: "12 Forest Lane",
		City:         "Nairobi",
		Latitude:     -1.2345,
		Longitude:    36.8123,
		MaxGuests:    4,
		Bedrooms:     2,
		Beds:         2,
		Bathrooms:    1.5,
		NightlyPrice: 8500,
		CleaningFee:  1200,
		MinNights:    1,
		MaxNights:    30,
	}
}

func TestListingInputNormalizeDefaultsAndRounding(t *testing.T) {
	input := validListingInput()
	input.PropertyType = "  COTTAGE  "
	input.NightlyPrice = 8500.006
	input.CleaningFee = 1199.994
	input.MinNights = 0
	input.MaxNights = 0

	normalized, err := input.Normalize()
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if normalized.PropertyType != "cottage" {
		t.Errorf("property type = %q, want cottage", normalized.PropertyType)
	}
	if normalized.Country != "Kenya" {
		t.Errorf("country = %q, want Kenya", normalized.Country)
	}
	if normalized.NightlyPrice != 8500.01 {
		t.Errorf("nightly price = %v, want 8500.01", normalized.NightlyPrice)
	}
	if normalized.CleaningFee != 1199.99 {
		t.Errorf("cleaning fee = %v, want 1199.99", normalized.CleaningFee)
	}
	if normalized.MinNights != 1 || normalized.MaxNights != 365 {
		t.Errorf("night defaults = %d/%d, want 1/365", normalized.MinNights, normalized.MaxNights)
	}
}

func TestListingInputNormalizeRejectsInvalidFields(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ListingInput)
	}{
		{"short title", func(in *ListingInput) { in.Title = "hi" }},
		{"unknown property type", func(in *ListingInput) { in.PropertyType = "castle" }},
		{"latitude", func(in *ListingInput) { in.Latitude = 91 }},
		{"longitude", func(in *ListingInput) { in.Longitude = -181 }},
		{"zero guests", func(in *ListingInput) { in.MaxGuests = 0 }},
		{"no beds", func(in *ListingInput) { in.Beds = 0 }},
		{"zero price", func(in *ListingInput) { in.NightlyPrice = 0 }},
		{"negative cleaning fee", func(in *ListingInput) { in.CleaningFee = -1 }},
		{"night order", func(in *ListingInput) { in.MinNights = 10; in.MaxNights = 3 }},
		{"too many nights", func(in *ListingInput) { in.MaxNights = 366 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validListingInput()
			test.mutate(&input)
			if _, err := input.Normalize(); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("Normalize() error = %v, want ErrInvalidInput", err)
			}
		})
	}
}

func TestListingInputReadyToPublish(t *testing.T) {
	input, err := validListingInput().Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if err := input.ReadyToPublish(1); err != nil {
		t.Fatalf("ReadyToPublish() with a complete draft = %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*ListingInput)
		photos int
	}{
		{"missing street", func(in *ListingInput) { in.AddressLine1 = " " }, 1},
		{"missing city", func(in *ListingInput) { in.City = "" }, 1},
		{"missing coordinates", func(in *ListingInput) { in.Latitude = 0; in.Longitude = 0 }, 1},
		{"missing price", func(in *ListingInput) { in.NightlyPrice = 0 }, 1},
		{"missing photo", func(in *ListingInput) {}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := input
			test.mutate(&candidate)
			if err := candidate.ReadyToPublish(test.photos); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("ReadyToPublish() error = %v, want ErrInvalidInput", err)
			}
		})
	}
}

func TestParseStayRange(t *testing.T) {
	checkIn, checkOut, nights, err := parseStayRange("2026-11-01", "2026-11-04")
	if err != nil {
		t.Fatalf("parseStayRange() error = %v", err)
	}
	if nights != 3 {
		t.Errorf("nights = %d, want 3", nights)
	}
	if formatDate(checkIn) != "2026-11-01" || formatDate(checkOut) != "2026-11-04" {
		t.Errorf("range = %s..%s", formatDate(checkIn), formatDate(checkOut))
	}

	tests := []struct {
		name     string
		checkIn  string
		checkOut string
	}{
		{"bad check-in", "01-11-2026", "2026-11-04"},
		{"empty check-out", "2026-11-01", ""},
		{"same day", "2026-11-01", "2026-11-01"},
		{"reversed", "2026-11-04", "2026-11-01"},
		{"too long", "2026-01-01", "2027-01-02"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, _, _, err := parseStayRange(test.checkIn, test.checkOut); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("parseStayRange() error = %v, want ErrInvalidInput", err)
			}
		})
	}
}

func TestOptionalStayRange(t *testing.T) {
	if _, _, _, err := optionalStayRange("", ""); err != nil {
		t.Fatalf("empty optional range should be allowed: %v", err)
	}
	if _, _, _, err := optionalStayRange("2026-11-01", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("half a range error = %v, want ErrInvalidInput", err)
	}
}

func TestNormalizePhotoURL(t *testing.T) {
	if got, err := normalizePhotoURL(" https://images.example.com/a.jpg "); err != nil || got != "https://images.example.com/a.jpg" {
		t.Fatalf("valid URL = %q, %v", got, err)
	}
	for _, raw := range []string{"", "file:///tmp/a.jpg", "data:image/png;base64,abc", "/relative.jpg", "https://"} {
		if _, err := normalizePhotoURL(raw); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("normalizePhotoURL(%q) error = %v, want ErrInvalidInput", raw, err)
		}
	}
}

func TestQuoteBooking(t *testing.T) {
	subtotal, serviceFee, total := quoteBooking(8500, 1200, 3, 5)
	if subtotal != 25500 {
		t.Errorf("subtotal = %v, want 25500", subtotal)
	}
	if serviceFee != 1275 {
		t.Errorf("service fee = %v, want 1275", serviceFee)
	}
	if total != 27975 {
		t.Errorf("total = %v, want 27975", total)
	}
}

func TestQuoteBookingRoundsToCents(t *testing.T) {
	subtotal, serviceFee, total := quoteBooking(8333.33, 999.99, 3, 5)
	if subtotal != 24999.99 {
		t.Errorf("subtotal = %v, want 24999.99", subtotal)
	}
	if serviceFee != 1250 {
		t.Errorf("service fee = %v, want 1250", serviceFee)
	}
	if total != 27249.98 {
		t.Errorf("total = %v, want 27249.98", total)
	}
}

func TestQuoteBookingZeroFeePercent(t *testing.T) {
	_, serviceFee, total := quoteBooking(5000, 0, 2, 0)
	if serviceFee != 0 || total != 10000 {
		t.Errorf("zero-fee quote = fee %v total %v, want 0 / 10000", serviceFee, total)
	}
}

func TestMapBookingDBError(t *testing.T) {
	conflict := mapBookingDBError(&pq.Error{Code: "23P01"})
	if !errors.Is(conflict, ErrConflict) {
		t.Errorf("exclusion violation = %v, want ErrConflict", conflict)
	}
	notFound := mapBookingDBError(&pq.Error{Code: "23503"})
	if !errors.Is(notFound, ErrNotFound) {
		t.Errorf("foreign-key violation = %v, want ErrNotFound", notFound)
	}
	original := errors.New("connection reset")
	if got := mapBookingDBError(original); got != original {
		t.Errorf("unrelated error = %v, want original", got)
	}
}

func TestBookingOverlapConstraintIsDeclared(t *testing.T) {
	// The exclusion constraint is the authoritative overlap guard; the service
	// pre-check is only a friendly fast path. Keep the declaration covered here
	// so a migration edit cannot silently drop it.
	migrationBytes, err := os.ReadFile("../migrations/001_estay.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	migration := string(migrationBytes)
	for _, fragment := range []string{
		"CONSTRAINT bookings_no_overlap",
		"EXCLUDE USING gist",
		"daterange(check_in, check_out, '[)')",
		"WHERE (status IN ('pending', 'confirmed'))",
	} {
		if !strings.Contains(migration, fragment) {
			t.Errorf("migration is missing %q", fragment)
		}
	}
}

func TestServiceFeeClampsInvalidConfiguration(t *testing.T) {
	for _, configured := range []float64{-1, 101} {
		service := New(nil, configured)
		if service.feePercent != 5 {
			t.Errorf("New(nil, %v).feePercent = %v, want 5", configured, service.feePercent)
		}
	}
	service := New(nil, 7.5)
	if service.feePercent != 7.5 {
		t.Errorf("valid fee percent = %v, want 7.5", service.feePercent)
	}
	if service.now().IsZero() {
		t.Error("service clock is not set")
	}
}

func TestFormatDateIsUTC(t *testing.T) {
	location := time.FixedZone("UTC+3", 3*60*60)
	value := time.Date(2026, 11, 1, 1, 30, 0, 0, location)
	if got := formatDate(value); got != "2026-11-01" {
		t.Errorf("formatDate() = %q, want 2026-11-01", got)
	}
}
