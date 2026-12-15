package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Domain errors. The HTTP and gRPC transports map these to status codes.
var (
	ErrInvalidInput       = errors.New("invalid cinema request")
	ErrNotFound           = errors.New("cinema record not found")
	ErrConflict           = errors.New("cinema state conflict")
	ErrPaymentUnavailable = errors.New("wallet payment is unavailable")
	ErrInsufficientFunds  = errors.New("insufficient wallet funds")
	ErrPaymentRejected    = errors.New("wallet payment was rejected")
)

const (
	MovieStatusNowPlaying = "now_playing"
	MovieStatusComingSoon = "coming_soon"
	MovieStatusArchived   = "archived"

	ShowtimeStatusScheduled = "scheduled"
	ShowtimeStatusCancelled = "cancelled"

	BookingStatusPending   = "pending"
	BookingStatusConfirmed = "confirmed"
	BookingStatusCancelled = "cancelled"
	BookingStatusExpired   = "expired"
	PaymentStatusUnpaid    = "unpaid"
	PaymentStatusPaid      = "paid"

	SeatStatusAvailable = "available"
	SeatStatusHeld      = "held"
	SeatStatusBooked    = "booked"

	maxSeatRows        = 26
	maxSeatsPerRow     = 30
	maxSeatsPerBooking = 10
)

var validMovieStatuses = map[string]bool{
	MovieStatusNowPlaying: true,
	MovieStatusComingSoon: true,
	MovieStatusArchived:   true,
}

var validBookingStatuses = map[string]bool{
	BookingStatusPending:   true,
	BookingStatusConfirmed: true,
	BookingStatusCancelled: true,
	BookingStatusExpired:   true,
}

type Movie struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Synopsis        string    `json:"synopsis"`
	Genre           string    `json:"genre"`
	AgeRating       string    `json:"age_rating"`
	DurationMinutes int       `json:"duration_minutes"`
	PosterURL       string    `json:"poster_url"`
	TrailerURL      string    `json:"trailer_url"`
	ReleaseDate     string    `json:"release_date"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Cinema struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Address   string    `json:"address"`
	City      string    `json:"city"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Phone     string    `json:"phone"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Showtime struct {
	ID                   string    `json:"id"`
	MovieID              string    `json:"movie_id"`
	MovieTitle           string    `json:"movie_title"`
	MoviePosterURL       string    `json:"movie_poster_url"`
	MovieDurationMinutes int       `json:"movie_duration_minutes"`
	CinemaID             string    `json:"cinema_id"`
	CinemaName           string    `json:"cinema_name"`
	CinemaAddress        string    `json:"cinema_address"`
	City                 string    `json:"city"`
	Latitude             float64   `json:"latitude"`
	Longitude            float64   `json:"longitude"`
	HallName             string    `json:"hall_name"`
	StartsAt             time.Time `json:"starts_at"`
	PriceKES             float64   `json:"price_kes"`
	Currency             string    `json:"currency"`
	SeatRows             int       `json:"seat_rows"`
	// SeatsPerRow is the maximum row size retained for older clients.
	SeatsPerRow    int    `json:"seats_per_row"`
	RowSeatCounts  []int  `json:"row_seat_counts"`
	TotalSeats     int    `json:"total_seats"`
	AvailableSeats int    `json:"available_seats"`
	Status         string `json:"status"`
}

type Seat struct {
	Code     string `json:"code"`
	RowLabel string `json:"row_label"`
	Number   int    `json:"number"`
	Status   string `json:"status"`
}

type BookingSeat struct {
	Code     string  `json:"code"`
	PriceKES float64 `json:"price_kes"`
}

type Booking struct {
	ID                   string        `json:"id"`
	UserID               string        `json:"user_id"`
	ShowtimeID           string        `json:"showtime_id"`
	MovieTitle           string        `json:"movie_title"`
	CinemaName           string        `json:"cinema_name"`
	HallName             string        `json:"hall_name"`
	StartsAt             time.Time     `json:"starts_at"`
	TotalKES             float64       `json:"total_kes"`
	Currency             string        `json:"currency"`
	Status               string        `json:"status"`
	PaymentStatus        string        `json:"payment_status"`
	PaymentTransactionID string        `json:"payment_transaction_id"`
	PaidAt               *time.Time    `json:"paid_at,omitempty"`
	ExpiresAt            time.Time     `json:"expires_at"`
	Seats                []BookingSeat `json:"seats"`
	GuestNote            string        `json:"guest_note"`
	CreatedAt            time.Time     `json:"created_at"`
	UpdatedAt            time.Time     `json:"updated_at"`
}

type PaymentSource interface {
	Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (string, error)
}

type MovieInput struct {
	Title           string
	Synopsis        string
	Genre           string
	AgeRating       string
	DurationMinutes int
	PosterURL       string
	TrailerURL      string
	ReleaseDate     string
	Status          string
}

type CinemaInput struct {
	Name      string
	Address   string
	City      string
	Latitude  float64
	Longitude float64
	Phone     string
}

type ShowtimeInput struct {
	MovieID  string
	CinemaID string
	HallName string
	StartsAt string
	PriceKES float64
	// SeatRows and SeatsPerRow are accepted for older uniform-layout callers.
	SeatRows      int
	SeatsPerRow   int
	RowSeatCounts []int
}

type MovieFilter struct {
	Status string
	Query  string
	Limit  int
	Offset int
}

type CinemaFilter struct {
	City   string
	Query  string
	Limit  int
	Offset int
}

type ShowtimeFilter struct {
	MovieID  string
	CinemaID string
	City     string
	From     string
	To       string
	Limit    int
	Offset   int
}

func (in MovieInput) Normalize() (MovieInput, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Synopsis = strings.TrimSpace(in.Synopsis)
	in.Genre = strings.TrimSpace(in.Genre)
	in.AgeRating = strings.TrimSpace(in.AgeRating)
	in.PosterURL = strings.TrimSpace(in.PosterURL)
	in.TrailerURL = strings.TrimSpace(in.TrailerURL)
	in.ReleaseDate = strings.TrimSpace(in.ReleaseDate)
	in.Status = strings.ToLower(strings.TrimSpace(in.Status))

	if len(in.Title) < 1 || len(in.Title) > 200 {
		return in, invalid("title must be between 1 and 200 characters")
	}
	if len(in.Synopsis) > 5000 || len(in.Genre) > 80 || len(in.AgeRating) > 20 {
		return in, invalid("movie text field is too long")
	}
	if in.DurationMinutes < 1 || in.DurationMinutes > 600 {
		return in, invalid("duration_minutes must be between 1 and 600")
	}
	if len(in.PosterURL) > 1000 || len(in.TrailerURL) > 1000 {
		return in, invalid("poster_url/trailer_url are too long")
	}
	if in.ReleaseDate != "" {
		if _, err := time.Parse("2006-01-02", in.ReleaseDate); err != nil {
			return in, invalid("release_date must be YYYY-MM-DD")
		}
	}
	if in.Status == "" {
		in.Status = MovieStatusComingSoon
	}
	if !validMovieStatuses[in.Status] {
		return in, invalid("status must be now_playing, coming_soon or archived")
	}
	return in, nil
}

func (in CinemaInput) Normalize() (CinemaInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Address = strings.TrimSpace(in.Address)
	in.City = strings.TrimSpace(in.City)
	in.Phone = strings.TrimSpace(in.Phone)
	if len(in.Name) < 1 || len(in.Name) > 160 {
		return in, invalid("name must be between 1 and 160 characters")
	}
	if len(in.Address) > 300 || len(in.City) > 100 || len(in.Phone) > 40 {
		return in, invalid("cinema text field is too long")
	}
	if in.Latitude < -90 || in.Latitude > 90 || in.Longitude < -180 || in.Longitude > 180 {
		return in, invalid("latitude/longitude are out of range")
	}
	return in, nil
}

func (in ShowtimeInput) Normalize(now time.Time) (ShowtimeInput, error) {
	in.MovieID = strings.TrimSpace(in.MovieID)
	in.CinemaID = strings.TrimSpace(in.CinemaID)
	in.HallName = strings.TrimSpace(in.HallName)
	in.StartsAt = strings.TrimSpace(in.StartsAt)
	if in.MovieID == "" || in.CinemaID == "" {
		return in, invalid("movie_id and cinema_id are required")
	}
	if len(in.HallName) < 1 || len(in.HallName) > 80 {
		return in, invalid("hall_name must be between 1 and 80 characters")
	}
	startsAt, err := time.Parse(time.RFC3339, in.StartsAt)
	if err != nil {
		return in, invalid("starts_at must be an RFC3339 timestamp")
	}
	if !startsAt.After(now) {
		return in, invalid("starts_at must be in the future")
	}
	in.StartsAt = startsAt.UTC().Format(time.RFC3339)
	if in.PriceKES <= 0 || in.PriceKES > 10_000_000 {
		return in, invalid("price_kes must be greater than zero")
	}
	in.PriceKES = roundMoney(in.PriceKES)
	if len(in.RowSeatCounts) == 0 {
		if in.SeatRows < 1 || in.SeatRows > maxSeatRows {
			return in, invalid("seat_rows must be between 1 and 26")
		}
		if in.SeatsPerRow < 1 || in.SeatsPerRow > maxSeatsPerRow {
			return in, invalid("seats_per_row must be between 1 and 30")
		}
		in.RowSeatCounts = make([]int, in.SeatRows)
		for i := range in.RowSeatCounts {
			in.RowSeatCounts[i] = in.SeatsPerRow
		}
	} else {
		if len(in.RowSeatCounts) > maxSeatRows {
			return in, invalid("row_seat_counts must contain between 1 and 26 rows")
		}
		in.SeatRows = len(in.RowSeatCounts)
		in.SeatsPerRow = 0
		for _, count := range in.RowSeatCounts {
			if count < 1 || count > maxSeatsPerRow {
				return in, invalid("each row_seat_counts value must be between 1 and 30")
			}
			if count > in.SeatsPerRow {
				in.SeatsPerRow = count
			}
		}
	}
	return in, nil
}

// NormalizeSeatCodes trims and uppercases codes, rejects duplicates and caps
// one order at maxSeatsPerBooking seats. Layout bounds are checked separately
// because only the showtime knows them.
func NormalizeSeatCodes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, invalid("select at least one seat")
	}
	if len(raw) > maxSeatsPerBooking {
		return nil, invalid("a booking can hold at most 10 seats")
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		code := strings.ToUpper(strings.TrimSpace(value))
		if code == "" {
			return nil, invalid("seat code cannot be empty")
		}
		if _, _, err := parseSeatCode(code); err != nil {
			return nil, err
		}
		if seen[code] {
			return nil, invalid("seat %s was selected more than once", code)
		}
		seen[code] = true
		out = append(out, code)
	}
	return out, nil
}

func parseSeatCode(code string) (string, int, error) {
	if len(code) < 2 || len(code) > 3 {
		return "", 0, invalid("seat code %q is invalid", code)
	}
	row := code[0]
	if row < 'A' || row > 'Z' {
		return "", 0, invalid("seat code %q is invalid", code)
	}
	if code[1] == '0' {
		return "", 0, invalid("seat code %q is invalid", code)
	}
	number := 0
	for i := 1; i < len(code); i++ {
		ch := code[i]
		if ch < '0' || ch > '9' {
			return "", 0, invalid("seat code %q is invalid", code)
		}
		number = number*10 + int(ch-'0')
	}
	if number < 1 || number > maxSeatsPerRow {
		return "", 0, invalid("seat code %q is invalid", code)
	}
	return string(row), number, nil
}

func validateLayout(seatCodes []string, rowSeatCounts []int) error {
	if len(rowSeatCounts) < 1 || len(rowSeatCounts) > maxSeatRows {
		return invalid("showtime has an invalid seat layout")
	}
	for _, count := range rowSeatCounts {
		if count < 1 || count > maxSeatsPerRow {
			return invalid("showtime has an invalid seat layout")
		}
	}
	for _, code := range seatCodes {
		row, number, err := parseSeatCode(code)
		if err != nil {
			return err
		}
		rowIndex := int(row[0] - 'A')
		if rowIndex >= len(rowSeatCounts) || number > rowSeatCounts[rowIndex] {
			return invalid("seat %s does not exist in this showtime", code)
		}
	}
	return nil
}

func generateSeats(rowSeatCounts []int, occupied map[string]string) []Seat {
	totalSeats := 0
	for _, count := range rowSeatCounts {
		totalSeats += count
	}
	seats := make([]Seat, 0, totalSeats)
	for row, seatsPerRow := range rowSeatCounts {
		label := string(rune('A' + row))
		for number := 1; number <= seatsPerRow; number++ {
			code := fmt.Sprintf("%s%d", label, number)
			status := SeatStatusAvailable
			if occupied[code] != "" {
				status = occupied[code]
			}
			seats = append(seats, Seat{Code: code, RowLabel: label, Number: number, Status: status})
		}
	}
	return seats
}

func validBookingStatus(status string) bool {
	return validBookingStatuses[status]
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

func clampLimit(value int) int {
	if value <= 0 {
		return 20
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

func parseOptionalTime(raw, field string, fallback time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, invalid("%s must be an RFC3339 timestamp", field)
	}
	return parsed.UTC(), nil
}
