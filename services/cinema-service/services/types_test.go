package services

import (
	"errors"
	"testing"
	"time"
)

func TestNormalizeSeatCodes(t *testing.T) {
	codes, err := NormalizeSeatCodes([]string{" a1 ", "B12", "c30"})
	if err != nil {
		t.Fatalf("NormalizeSeatCodes: %v", err)
	}
	want := []string{"A1", "B12", "C30"}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("codes[%d] = %q, want %q", i, codes[i], want[i])
		}
	}
}

func TestNormalizeSeatCodesRejectsDuplicatesAndInvalidLayout(t *testing.T) {
	cases := [][]string{
		{"A1", "a1"},
		{"A0"},
		{"A31"},
		{"1A"},
		{""},
	}
	for _, input := range cases {
		if _, err := NormalizeSeatCodes(input); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("NormalizeSeatCodes(%v) error = %v, want ErrInvalidInput", input, err)
		}
	}
}

func TestNormalizeSeatCodesCapsTenSeats(t *testing.T) {
	input := []string{"A1", "A2", "A3", "A4", "A5", "A6", "A7", "A8", "A9", "A10", "A11"}
	if _, err := NormalizeSeatCodes(input); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
}

func TestValidateLayoutHonoursShowtimeBounds(t *testing.T) {
	if err := validateLayout([]string{"A1", "B2"}, []int{30, 2}); err != nil {
		t.Fatalf("valid layout rejected: %v", err)
	}
	if err := validateLayout([]string{"C1"}, []int{30, 2}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("row outside layout error = %v, want ErrInvalidInput", err)
	}
	if err := validateLayout([]string{"B3"}, []int{30, 2}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("seat outside row error = %v, want ErrInvalidInput", err)
	}
}

func TestGenerateSeatsMarksOccupiedSeats(t *testing.T) {
	seats := generateSeats([]int{3, 1}, map[string]string{
		"A1": SeatStatusHeld,
		"B1": SeatStatusBooked,
	})
	if len(seats) != 4 {
		t.Fatalf("seat count = %d, want 4", len(seats))
	}
	byCode := make(map[string]Seat, len(seats))
	for _, seat := range seats {
		byCode[seat.Code] = seat
	}
	if byCode["A1"].Status != SeatStatusHeld {
		t.Fatalf("A1 status = %q", byCode["A1"].Status)
	}
	if byCode["B1"].Status != SeatStatusBooked {
		t.Fatalf("B1 status = %q", byCode["B1"].Status)
	}
	if byCode["A2"].Status != SeatStatusAvailable {
		t.Fatalf("A2 status = %q", byCode["A2"].Status)
	}
	if _, exists := byCode["B2"]; exists {
		t.Fatal("B2 exists even though row B has only one seat")
	}
}

func TestMovieInputNormalize(t *testing.T) {
	input, err := MovieInput{
		Title: "  A Film  ", DurationMinutes: 120, Status: "NOW_PLAYING",
	}.Normalize()
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if input.Title != "A Film" || input.Status != MovieStatusNowPlaying {
		t.Fatalf("normalized = %+v", input)
	}

	if _, err := (MovieInput{Title: "x", DurationMinutes: 0}).Normalize(); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duration error = %v, want ErrInvalidInput", err)
	}
	if _, err := (MovieInput{Title: "x", DurationMinutes: 90, ReleaseDate: "14/11/2026"}).Normalize(); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("release date error = %v, want ErrInvalidInput", err)
	}
}

func TestShowtimeInputNormalizeRequiresFutureAndValidLayout(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	start := now.Add(2 * time.Hour).Format(time.RFC3339)
	legacy, err := (ShowtimeInput{
		MovieID: "movie", CinemaID: "cinema", HallName: "Screen 1",
		StartsAt: start, PriceKES: 850, SeatRows: 10, SeatsPerRow: 12,
	}).Normalize(now)
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if len(legacy.RowSeatCounts) != 10 || legacy.RowSeatCounts[0] != 12 || legacy.RowSeatCounts[9] != 12 {
		t.Fatalf("legacy uniform layout was not expanded: %v", legacy.RowSeatCounts)
	}
	if _, err := (ShowtimeInput{
		MovieID: "movie", CinemaID: "cinema", HallName: "Screen 1",
		StartsAt: now.Format(time.RFC3339), PriceKES: 850, SeatRows: 10, SeatsPerRow: 12,
	}).Normalize(now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("past showtime error = %v, want ErrInvalidInput", err)
	}
	if _, err := (ShowtimeInput{
		MovieID: "movie", CinemaID: "cinema", HallName: "Screen 1",
		StartsAt: start, PriceKES: 850, SeatRows: 27, SeatsPerRow: 12,
	}).Normalize(now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("layout error = %v, want ErrInvalidInput", err)
	}
	irregular, err := (ShowtimeInput{
		MovieID: "movie", CinemaID: "cinema", HallName: "Screen 2",
		StartsAt: start, PriceKES: 850, RowSeatCounts: []int{12, 10, 8},
	}).Normalize(now)
	if err != nil {
		t.Fatalf("irregular layout: %v", err)
	}
	if irregular.SeatRows != 3 || irregular.SeatsPerRow != 12 {
		t.Fatalf("layout summary = %d rows, max %d seats, want 3 rows, max 12", irregular.SeatRows, irregular.SeatsPerRow)
	}
	if len(irregular.RowSeatCounts) != 3 || irregular.RowSeatCounts[0] != 12 || irregular.RowSeatCounts[1] != 10 || irregular.RowSeatCounts[2] != 8 {
		t.Fatalf("irregular layout was not preserved: %v", irregular.RowSeatCounts)
	}
	if _, err := (ShowtimeInput{
		MovieID: "movie", CinemaID: "cinema", HallName: "Screen 2",
		StartsAt: start, PriceKES: 850, RowSeatCounts: []int{12, 0, 8},
	}).Normalize(now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("zero-seat row error = %v, want ErrInvalidInput", err)
	}
}
