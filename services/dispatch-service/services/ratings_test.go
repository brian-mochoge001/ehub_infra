package services

import "testing"

func TestNormalizeRatingDerivesKindFromScore(t *testing.T) {
	cases := []struct {
		name  string
		input NewRating
		kind  string
	}{
		{"one is a complaint", NewRating{Score: 1}, RatingKindComplaint},
		{"two is a complaint", NewRating{Score: 2}, RatingKindComplaint},
		{"three is neutral", NewRating{Score: 3}, RatingKindNeutral},
		{"four is a compliment", NewRating{Score: 4}, RatingKindCompliment},
		{"five is a compliment", NewRating{Score: 5}, RatingKindCompliment},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeRating(tc.input)
			if err != nil {
				t.Fatalf("normalizeRating(%d) error = %v", tc.input.Score, err)
			}
			if got.Kind != tc.kind {
				t.Fatalf("kind = %q, want %q", got.Kind, tc.kind)
			}
		})
	}
}

func TestNormalizeRatingKeepsAnExplicitKind(t *testing.T) {
	// A five-star compliment and a five-star complaint are both valid: the
	// author's words win over the score.
	got, err := normalizeRating(NewRating{Score: 5, Kind: "Complaint"})
	if err != nil {
		t.Fatalf("normalizeRating error = %v", err)
	}
	if got.Kind != RatingKindComplaint {
		t.Fatalf("kind = %q, want the explicit complaint", got.Kind)
	}
}

func TestNormalizeRatingRejectsBadInput(t *testing.T) {
	if _, err := normalizeRating(NewRating{Score: 0}); err == nil {
		t.Fatal("score 0 was accepted")
	}
	if _, err := normalizeRating(NewRating{Score: 6}); err == nil {
		t.Fatal("score 6 was accepted")
	}
	if _, err := normalizeRating(NewRating{Score: 3, Kind: "rant"}); err == nil {
		t.Fatal("an unknown kind was accepted")
	}
}

func TestNormalizeRatingTrimsAndTruncatesTheComment(t *testing.T) {
	long := make([]rune, 1200)
	for i := range long {
		long[i] = 'a'
	}
	got, err := normalizeRating(NewRating{Score: 4, Comment: "  " + string(long) + "  "})
	if err != nil {
		t.Fatalf("normalizeRating error = %v", err)
	}
	if len([]rune(got.Comment)) != 1000 {
		t.Fatalf("comment length = %d, want 1000", len([]rune(got.Comment)))
	}
}

func TestValidSubjectRole(t *testing.T) {
	if !validSubjectRole(RatingSubjectDriver) || !validSubjectRole(RatingSubjectCustomer) {
		t.Fatal("a known role was rejected")
	}
	if validSubjectRole("merchant") {
		t.Fatal("an unknown role was accepted")
	}
}
