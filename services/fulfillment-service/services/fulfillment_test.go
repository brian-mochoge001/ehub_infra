package services

import "testing"

func TestStatusTransitionAllowed(t *testing.T) {
	allowed := map[string][]string{
		"pending":    {"assigned", "cancelled"},
		"assigned":   {"picked_up", "cancelled"},
		"picked_up":  {"in_transit", "cancelled"},
		"in_transit": {"delivered", "cancelled"},
	}

	for from, toStates := range allowed {
		for _, to := range toStates {
			if !StatusTransitionAllowed(from, to) {
				t.Fatalf("expected %s -> %s to be allowed", from, to)
			}
		}
	}

	if StatusTransitionAllowed("pending", "delivered") {
		t.Fatal("expected pending -> delivered to be rejected")
	}
}

func TestNormalizeStatus(t *testing.T) {
	if NormalizeStatus("DELIVERED") != "delivered" {
		t.Fatal("expected uppercase delivered to normalize to lowercase")
	}
	if NormalizeStatus(" assigned ") != "assigned" {
		t.Fatal("expected whitespace trimmed and lowercase normalized")
	}
}
