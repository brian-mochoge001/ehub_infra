package services

import (
	"errors"
	"testing"
	"time"
)

func validTripInput(now time.Time) TripInput {
	return TripInput{
		Mode: "flight", ProviderID: "airline-1", ProviderName: "Example Air",
		Origin: "Nairobi", Destination: "Mombasa",
		DepartureAt: now.Add(24 * time.Hour).Format(time.RFC3339),
		ArrivalAt:   now.Add(26 * time.Hour).Format(time.RFC3339),
		Currency:    "kes",
		Seats: []SeatInput{
			{Code: "1a", RowLabel: "1", Number: 1, Column: 1, SeatType: "window", FareTierKey: "Economy", FareTierName: "Economy", Price: 12500.456, IsWindow: true},
			{Code: "1b", RowLabel: "1", Number: 2, Column: 2, SeatType: "middle", FareTierKey: "Economy", FareTierName: "Economy", Price: 11800},
			{Code: "2a", RowLabel: "2", Number: 1, Column: 1, SeatType: "window", FareTierKey: "business", FareTierName: "Business", Price: 24000},
		},
	}
}

func TestTripInputNormalizesProviderSeatLayoutAndPrices(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	input, err := validTripInput(now).Normalize(now)
	if err != nil {
		t.Fatal(err)
	}
	if input.Mode != ModeFlight || input.Currency != "KES" || input.Seats[0].Code != "1A" {
		t.Fatalf("normalized trip = %+v", input)
	}
	if input.Seats[0].FareTierKey != "economy" || input.Seats[0].Price != 12500.46 {
		t.Fatalf("normalized seat = %+v", input.Seats[0])
	}
	if !input.Seats[0].IsWindow || input.Seats[2].RowLabel != "2" {
		t.Fatalf("provider seat configuration was not retained: %+v", input.Seats)
	}
}

func TestTripInputRejectsInvalidRouteAndDuplicateSeats(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	input := validTripInput(now)
	input.Destination = " Nairobi "
	if _, err := input.Normalize(now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("same origin/destination error = %v", err)
	}

	input = validTripInput(now)
	input.Seats[1].Code = "1A"
	if _, err := input.Normalize(now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duplicate seat error = %v", err)
	}

	input = validTripInput(now)
	input.Seats = input.Seats[:0]
	if _, err := input.Normalize(now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty layout error = %v", err)
	}
}

func TestNormalizeSeatCodesRequiresOneUniqueSeatPerPassenger(t *testing.T) {
	if _, err := NormalizeSeatCodes([]string{"A1"}, 2); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("seat count error = %v", err)
	}
	if _, err := NormalizeSeatCodes([]string{"A1", "a1"}, 2); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duplicate seat error = %v", err)
	}
	seats, err := NormalizeSeatCodes([]string{"a1", "A2"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if seats[0] != "A1" || seats[1] != "A2" {
		t.Fatalf("normalized seat codes = %v", seats)
	}
}

func TestTripFilterRequiresExactRouteDateAndCapacity(t *testing.T) {
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	filter, err := (TripFilter{
		Mode: "bus", Origin: " Nairobi ", Destination: "Mombasa",
		DepartureDate: "2026-05-03", PassengerCount: 2,
	}).Normalize(now)
	if err != nil {
		t.Fatal(err)
	}
	if filter.Mode != ModeBus || filter.PassengerCount != 2 || filter.Limit == 0 {
		t.Fatalf("normalized filter = %+v", filter)
	}
	filter.DepartureDate = "2026-05-01"
	if _, err := filter.Normalize(now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("past date error = %v", err)
	}
}
