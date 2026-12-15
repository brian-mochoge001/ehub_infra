package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var (
	ErrInvalidInput       = errors.New("invalid travel request")
	ErrNotFound           = errors.New("travel record not found")
	ErrConflict           = errors.New("travel state conflict")
	ErrPaymentUnavailable = errors.New("wallet payment is unavailable")
	ErrInsufficientFunds  = errors.New("insufficient wallet funds")
	ErrPaymentRejected    = errors.New("wallet payment was rejected")
)

const (
	ModeBus                = "bus"
	ModeFlight             = "flight"
	TripStatusScheduled    = "scheduled"
	TripStatusCancelled    = "cancelled"
	BookingStatusPending   = "pending"
	BookingStatusConfirmed = "confirmed"
	BookingStatusCancelled = "cancelled"
	BookingStatusExpired   = "expired"
	PaymentStatusUnpaid    = "unpaid"
	PaymentStatusPaid      = "paid"
	SeatStatusAvailable    = "available"
	SeatStatusHeld         = "held"
	SeatStatusBooked       = "booked"
	maxSeatsPerTrip        = 500
	maxSeatsPerBooking     = 10
)

type FareTier struct {
	Key            string
	Name           string
	FromPrice      float64
	AvailableSeats int
	Currency       string
}

type Trip struct {
	ID             string
	Mode           string
	ProviderID     string
	ProviderName   string
	Origin         string
	Destination    string
	DepartureAt    time.Time
	ArrivalAt      time.Time
	VehicleName    string
	Currency       string
	AvailableSeats int
	LowestFare     float64
	Status         string
	FareTiers      []FareTier
}

type Seat struct {
	Code         string
	RowLabel     string
	Number       int
	Column       int
	SeatType     string
	FareTierKey  string
	FareTierName string
	Price        float64
	Currency     string
	IsWindow     bool
	Status       string
}

type BookingSeat struct {
	Code         string
	SeatType     string
	FareTierKey  string
	FareTierName string
	Price        float64
}

type Booking struct {
	ID                   string
	UserID               string
	TripID               string
	Mode                 string
	ProviderName         string
	Origin               string
	Destination          string
	DepartureAt          time.Time
	ArrivalAt            time.Time
	PassengerCount       int
	TotalAmount          float64
	Currency             string
	Status               string
	PaymentStatus        string
	PaymentTransactionID string
	PaidAt               *time.Time
	ExpiresAt            time.Time
	Seats                []BookingSeat
	CreatedAt            time.Time
}

type PaymentSource interface {
	Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (string, error)
}

type SeatInput struct {
	Code         string
	RowLabel     string
	Number       int
	Column       int
	SeatType     string
	FareTierKey  string
	FareTierName string
	Price        float64
	IsWindow     bool
}

type TripInput struct {
	Mode         string
	ProviderID   string
	ProviderName string
	Origin       string
	Destination  string
	DepartureAt  string
	ArrivalAt    string
	VehicleName  string
	Currency     string
	Seats        []SeatInput
}

type TripFilter struct {
	Mode           string
	Origin         string
	Destination    string
	DepartureDate  string
	PassengerCount int
	FareTierKey    string
	Limit          int
	Offset         int
}

func (in TripInput) Normalize(now time.Time) (TripInput, error) {
	in.Mode = strings.ToLower(strings.TrimSpace(in.Mode))
	in.ProviderID = strings.TrimSpace(in.ProviderID)
	in.ProviderName = strings.TrimSpace(in.ProviderName)
	in.Origin = strings.TrimSpace(in.Origin)
	in.Destination = strings.TrimSpace(in.Destination)
	in.VehicleName = strings.TrimSpace(in.VehicleName)
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	in.DepartureAt = strings.TrimSpace(in.DepartureAt)
	in.ArrivalAt = strings.TrimSpace(in.ArrivalAt)

	if in.Mode != ModeBus && in.Mode != ModeFlight {
		return in, invalid("mode must be bus or flight")
	}
	if in.ProviderID == "" || len(in.ProviderID) > 160 || in.ProviderName == "" || len(in.ProviderName) > 160 {
		return in, invalid("provider_id and provider_name are required and must be at most 160 characters")
	}
	if in.Origin == "" || len(in.Origin) > 160 || in.Destination == "" || len(in.Destination) > 160 {
		return in, invalid("origin and destination are required and must be at most 160 characters")
	}
	if strings.EqualFold(in.Origin, in.Destination) {
		return in, invalid("origin and destination must differ")
	}
	if len(in.VehicleName) > 100 {
		return in, invalid("vehicle_name must be at most 100 characters")
	}
	if len(in.Currency) != 3 || !isUpperASCII(in.Currency) {
		return in, invalid("currency must be a three-letter ISO code")
	}
	departure, err := time.Parse(time.RFC3339, in.DepartureAt)
	if err != nil || !departure.After(now) {
		return in, invalid("departure_at must be a future RFC3339 timestamp")
	}
	arrival, err := time.Parse(time.RFC3339, in.ArrivalAt)
	if err != nil || !arrival.After(departure) {
		return in, invalid("arrival_at must be an RFC3339 timestamp after departure_at")
	}
	in.DepartureAt = departure.UTC().Format(time.RFC3339)
	in.ArrivalAt = arrival.UTC().Format(time.RFC3339)
	if len(in.Seats) == 0 || len(in.Seats) > maxSeatsPerTrip {
		return in, invalid("seats must contain between 1 and 500 seats")
	}

	seenCodes := make(map[string]bool, len(in.Seats))
	seenPositions := make(map[string]bool, len(in.Seats))
	tierNames := make(map[string]string)
	for i := range in.Seats {
		seat := &in.Seats[i]
		seat.Code = strings.ToUpper(strings.TrimSpace(seat.Code))
		seat.RowLabel = strings.ToUpper(strings.TrimSpace(seat.RowLabel))
		seat.SeatType = strings.ToLower(strings.TrimSpace(seat.SeatType))
		seat.FareTierKey = strings.ToLower(strings.TrimSpace(seat.FareTierKey))
		seat.FareTierName = strings.TrimSpace(seat.FareTierName)
		if seat.Code == "" || len(seat.Code) > 8 || seat.RowLabel == "" || len(seat.RowLabel) > 8 {
			return in, invalid("seat code and row_label are required and must be at most 8 characters")
		}
		if seat.Number < 1 || seat.Number > 100 || seat.Column < 1 || seat.Column > 100 {
			return in, invalid("seat number and column must be between 1 and 100")
		}
		if seat.SeatType == "" {
			seat.SeatType = "standard"
		}
		if len(seat.SeatType) > 40 || !validKey(seat.FareTierKey) || seat.FareTierName == "" || len(seat.FareTierName) > 80 {
			return in, invalid("each seat needs a valid seat_type, fare_tier_key and fare_tier_name")
		}
		if previousName, exists := tierNames[seat.FareTierKey]; exists && previousName != seat.FareTierName {
			return in, invalid("fare tier %s must have one consistent name", seat.FareTierKey)
		}
		tierNames[seat.FareTierKey] = seat.FareTierName
		if seat.Price <= 0 || seat.Price > 10_000_000 {
			return in, invalid("each seat price must be greater than zero and at most 10000000")
		}
		seat.Price = roundMoney(seat.Price)
		if seenCodes[seat.Code] {
			return in, invalid("seat code %s is duplicated", seat.Code)
		}
		position := seat.RowLabel + "\x00" + fmt.Sprint(seat.Number)
		if seenPositions[position] {
			return in, invalid("row %s seat number %d is duplicated", seat.RowLabel, seat.Number)
		}
		seenCodes[seat.Code] = true
		seenPositions[position] = true
	}
	return in, nil
}

func (filter TripFilter) Normalize(now time.Time) (TripFilter, error) {
	filter.Mode = strings.ToLower(strings.TrimSpace(filter.Mode))
	filter.Origin = strings.TrimSpace(filter.Origin)
	filter.Destination = strings.TrimSpace(filter.Destination)
	filter.DepartureDate = strings.TrimSpace(filter.DepartureDate)
	filter.FareTierKey = strings.ToLower(strings.TrimSpace(filter.FareTierKey))
	if filter.Mode != ModeBus && filter.Mode != ModeFlight {
		return filter, invalid("mode must be bus or flight")
	}
	if filter.Origin == "" || len(filter.Origin) > 160 || filter.Destination == "" || len(filter.Destination) > 160 {
		return filter, invalid("origin and destination are required and must be at most 160 characters")
	}
	if strings.EqualFold(filter.Origin, filter.Destination) {
		return filter, invalid("origin and destination must differ")
	}
	date, err := time.Parse("2006-01-02", filter.DepartureDate)
	if err != nil {
		return filter, invalid("departure_date must be YYYY-MM-DD")
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if date.Before(today) {
		return filter, invalid("departure_date cannot be in the past")
	}
	if filter.PassengerCount < 1 || filter.PassengerCount > maxSeatsPerBooking {
		return filter, invalid("passenger_count must be between 1 and 10")
	}
	if filter.FareTierKey != "" && !validKey(filter.FareTierKey) {
		return filter, invalid("fare_tier_key is invalid")
	}
	filter.Limit = clampLimit(filter.Limit)
	filter.Offset = clampOffset(filter.Offset)
	return filter, nil
}

func NormalizeSeatCodes(raw []string, passengerCount int) ([]string, error) {
	if passengerCount < 1 || passengerCount > maxSeatsPerBooking {
		return nil, invalid("passenger_count must be between 1 and 10")
	}
	if len(raw) != passengerCount {
		return nil, invalid("select exactly one seat per passenger")
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		code := strings.ToUpper(strings.TrimSpace(value))
		if code == "" || len(code) > 8 {
			return nil, invalid("seat code is invalid")
		}
		if seen[code] {
			return nil, invalid("seat code %s was selected more than once", code)
		}
		seen[code] = true
		out = append(out, code)
	}
	return out, nil
}

func validKey(key string) bool {
	if key == "" || len(key) > 40 {
		return false
	}
	for _, char := range key {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '_' && char != '-' {
			return false
		}
	}
	return true
}

func isUpperASCII(value string) bool {
	for _, char := range value {
		if char < 'A' || char > 'Z' {
			return false
		}
	}
	return true
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

func clampLimit(value int) int {
	if value <= 0 {
		return 50
	}
	if value > 100 {
		return 100
	}
	return value
}

func clampOffset(value int) int {
	if value < 0 {
		return 0
	}
	return value
}
