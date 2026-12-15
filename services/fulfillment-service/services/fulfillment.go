package services

import (
	"fmt"
	"strings"
)

var allowedTransitions = map[string][]string{
	"pending":    {"assigned", "cancelled"},
	"assigned":   {"picked_up", "cancelled"},
	"picked_up":  {"in_transit", "cancelled"},
	"in_transit": {"delivered", "cancelled"},
	"delivered":  {},
	"cancelled":  {},
}

var statusAliases = map[string]string{
	"requested": "pending",
	"accepted":  "assigned",
	"pickup":    "picked_up",
	"pickedup":  "picked_up",
	"picked_up": "picked_up",
	"delivery":  "in_transit",
	"completed": "delivered",
}

func NormalizeStatus(status string) string {
	trimmed := strings.ToLower(strings.TrimSpace(status))
	if alias, ok := statusAliases[trimmed]; ok {
		return alias
	}
	return trimmed
}

func StatusTransitionAllowed(fromStatus, toStatus string) bool {
	from := NormalizeStatus(fromStatus)
	to := NormalizeStatus(toStatus)
	if from == "" || to == "" {
		return false
	}
	for _, allowed := range allowedTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

func ValidateOrderStatusTransition(fromStatus, toStatus string) error {
	if !StatusTransitionAllowed(fromStatus, toStatus) {
		return fmt.Errorf("invalid status transition from %s to %s", fromStatus, toStatus)
	}
	return nil
}
