package services

import (
	"errors"
	"math"
	"testing"
)

func TestValidateMenuItem(t *testing.T) {
	tests := []struct {
		name  string
		input MenuItemInput
		valid bool
	}{
		{"valid item", MenuItemInput{BusinessID: "restaurant", Name: "Ugali", Price: 250}, true},
		{"missing restaurant", MenuItemInput{Name: "Ugali", Price: 250}, false},
		{"nonpositive price", MenuItemInput{BusinessID: "restaurant", Name: "Ugali", Price: 0}, false},
		{"three letter currency", MenuItemInput{BusinessID: "restaurant", Name: "Ugali", Price: 250, Currency: "KES"}, true},
		{"invalid currency", MenuItemInput{BusinessID: "restaurant", Name: "Ugali", Price: 250, Currency: "K"}, false},
		{"non-finite price", MenuItemInput{BusinessID: "restaurant", Name: "Ugali", Price: math.NaN()}, false},
		{"blank image", MenuItemInput{BusinessID: "restaurant", Name: "Ugali", Price: 250, ImageURLs: []string{" "}}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateMenuItem(test.input)
			if test.valid && err != nil {
				t.Fatalf("expected valid input, got %v", err)
			}
			if !test.valid && !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestNormalizePage(t *testing.T) {
	page, err := normalizePage(0, 0)
	if err != nil || page.Limit != 20 || page.Offset != 0 {
		t.Fatalf("unexpected default page: %+v, %v", page, err)
	}
	if _, err := normalizePage(101, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid page limit, got %v", err)
	}
	if _, err := normalizePage(20, -1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid offset, got %v", err)
	}
}
