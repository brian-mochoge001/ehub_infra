package services

import "testing"

func TestRoundMoney(t *testing.T) {
	tests := map[float64]float64{
		10.005: 10.01,
		10.004: 10.0,
		99.999: 100.0,
	}
	for input, want := range tests {
		if got := roundMoney(input); got != want {
			t.Fatalf("roundMoney(%v) = %v, want %v", input, got, want)
		}
	}
}

func TestPage(t *testing.T) {
	if limit, offset := page(0, -1, 50); limit != 50 || offset != 0 {
		t.Fatalf("page defaults = %d, %d", limit, offset)
	}
	if limit, offset := page(500, 10, 50); limit != 50 || offset != 10 {
		t.Fatalf("page cap = %d, %d", limit, offset)
	}
}

func TestValidProductStatus(t *testing.T) {
	for _, status := range []string{ProductStatusDraft, ProductStatusActive, ProductStatusArchived} {
		if !validProductStatus(status) {
			t.Fatalf("%q should be valid", status)
		}
	}
	if validProductStatus("published") {
		t.Fatal("unknown status should be invalid")
	}
}

func TestRecipientMatches(t *testing.T) {
	cases := []struct {
		verified  string
		recipient string
		want      bool
	}{
		{"John Peter Doe", "john doe peter", true},
		{"John Peter Doe", "JOHN-PETER DOE", true},
		{"John Peter Doe", "John Doe", false},
		{"John Doe", "John", false},
		{"John Doe", "", false},
		{"", "John Doe", false},
	}
	for _, tc := range cases {
		if got := RecipientMatches(tc.verified, tc.recipient); got != tc.want {
			t.Fatalf("RecipientMatches(%q, %q) = %v, want %v", tc.verified, tc.recipient, got, tc.want)
		}
	}
}
