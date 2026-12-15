package db

import "testing"

func TestToMinor(t *testing.T) {
	tests := []struct {
		name    string
		amount  float64
		want    int64
		wantErr bool
	}{
		{name: "whole KES", amount: 10, want: 1000},
		{name: "fractional amount", amount: 10.25, want: 1025},
		{name: "sub-cent precision", amount: 10.001, wantErr: true},
		{name: "zero", amount: 0, wantErr: true},
		{name: "negative", amount: -1, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ToMinor(test.amount)
			if (err != nil) != test.wantErr {
				t.Fatalf("ToMinor(%v) error = %v, wantErr %v", test.amount, err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("ToMinor(%v) = %d, want %d", test.amount, got, test.want)
			}
		})
	}
}

func TestValidatePhone(t *testing.T) {
	valid := []string{"254712345678", "+254712345678", "254 112345678"}
	for _, phone := range valid {
		if err := ValidatePhone(phone); err != nil {
			t.Errorf("ValidatePhone(%q) returned error: %v", phone, err)
		}
	}
	invalid := []string{"0712345678", "25471234567", "254812345678", "25471234567x"}
	for _, phone := range invalid {
		if err := ValidatePhone(phone); err == nil {
			t.Errorf("ValidatePhone(%q) should reject phone", phone)
		}
	}
}
