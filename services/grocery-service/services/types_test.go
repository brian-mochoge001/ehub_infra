package services

import (
	"errors"
	"math"
	"testing"
)

func TestValidateProduct(t *testing.T) {
	tests := []struct {
		name  string
		input ProductInput
		valid bool
	}{
		{"valid product", ProductInput{BusinessID: "store", Name: "Apples", Price: 100, StockQuantity: 5}, true},
		{"missing store", ProductInput{Name: "Apples", Price: 100, StockQuantity: 5}, false},
		{"negative stock", ProductInput{BusinessID: "store", Name: "Apples", Price: 100, StockQuantity: -1}, false},
		{"invalid currency", ProductInput{BusinessID: "store", Name: "Apples", Price: 100, Currency: "K", StockQuantity: 5}, false},
		{"non-finite price", ProductInput{BusinessID: "store", Name: "Apples", Price: math.NaN(), StockQuantity: 5}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateProduct(test.input)
			if test.valid && err != nil {
				t.Fatalf("expected valid input, got %v", err)
			}
			if !test.valid && !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestValidateStoreLocation(t *testing.T) {
	if err := validateStore(StoreInput{Name: "Market", HasLocation: true, Latitude: 91, Longitude: 0}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid coordinate error, got %v", err)
	}
	if err := validateStore(StoreInput{Name: "Market", HasLocation: true, Latitude: math.NaN(), Longitude: 0}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid non-finite coordinate error, got %v", err)
	}
}
