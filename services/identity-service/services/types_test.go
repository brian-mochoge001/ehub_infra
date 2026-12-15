package services

import (
	"testing"
	"time"
)

func TestNameMatches(t *testing.T) {
	tests := []struct {
		name     string
		account  string
		verified string
		want     bool
	}{
		{name: "same names reordered", account: "John Doe", verified: "DOE JOHN", want: true},
		{name: "middle name on id", account: "John Doe", verified: "John Mwangi Doe", want: true},
		{name: "punctuation", account: "Mary-Jane O'Neal", verified: "Mary Jane ONeal", want: true},
		{name: "single name is not a subset", account: "John", verified: "John Doe", want: false},
		{name: "different surname", account: "Jane Doe", verified: "John Doe", want: false},
		{name: "empty", account: "", verified: "John Doe", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := NameMatches(test.account, test.verified); got != test.want {
				t.Fatalf("NameMatches(%q, %q) = %v, want %v", test.account, test.verified, got, test.want)
			}
		})
	}
}

func TestDocumentNumberHandling(t *testing.T) {
	number, err := NormalizeDocumentNumber(DocumentNationalID, " 12 345-678 ")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if number != "12345678" {
		t.Fatalf("number = %q", number)
	}
	if got := MaskDocumentNumber(number); got != "****5678" {
		t.Fatalf("mask = %q", got)
	}
	first := HashDocumentNumber("pepper-one", number)
	second := HashDocumentNumber("pepper-one", number)
	third := HashDocumentNumber("pepper-two", number)
	if first != second {
		t.Fatal("hash is not deterministic for the same pepper")
	}
	if first == third {
		t.Fatal("hash did not change with the pepper")
	}
	if _, err := NormalizeDocumentNumber(DocumentNationalID, "ABC123"); err == nil {
		t.Fatal("expected letters to be rejected for a national ID")
	}
}

func TestIsAdult(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	if !IsAdult(time.Date(2008, 11, 16, 0, 0, 0, 0, time.UTC), now) {
		t.Fatal("18th birthday today should be eligible")
	}
	if IsAdult(time.Date(2008, 11, 17, 0, 0, 0, 0, time.UTC), now) {
		t.Fatal("one day under 18 should not be eligible")
	}
}

func TestParseDate(t *testing.T) {
	date, err := ParseDate("2000-01-31")
	if err != nil || date == nil || date.Format("2006-01-02") != "2000-01-31" {
		t.Fatalf("unexpected date: %v, %v", date, err)
	}
	if _, err := ParseDate("31/01/2000"); err == nil {
		t.Fatal("expected non-ISO date to fail")
	}
}
