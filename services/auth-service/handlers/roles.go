package handlers

import "strings"

var allowedRoles = map[string]struct{}{
	"user":            {},
	"customer":        {},
	"vendor":          {},
	"driver":          {},
	"host":            {},
	"c2c_seller":      {},
	"staff":           {},
	"store_staff":     {},
	"admin":           {},
	"executive_admin": {},
}

// selfAssignableRoles are the roles a caller may request while syncing a
// Firebase identity. Operational and administrative roles must be granted by
// an administrator through the database or an admin endpoint; accepting them
// from the request body would be privilege escalation.
var selfAssignableRoles = map[string]struct{}{
	"user":       {},
	"customer":   {},
	"vendor":     {},
	"driver":     {},
	"host":       {},
	"c2c_seller": {},
}

func IsAllowedRole(role string) bool {
	_, ok := allowedRoles[strings.TrimSpace(strings.ToLower(role))]
	return ok
}

func IsSelfAssignableRole(role string) bool {
	_, ok := selfAssignableRoles[strings.TrimSpace(strings.ToLower(role))]
	return ok
}

func NormalizeRoles(raw []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(raw))
	for _, role := range raw {
		normalized := strings.TrimSpace(strings.ToLower(role))
		if normalized == "" || !IsAllowedRole(normalized) {
			continue
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		out = append(out, normalized)
	}
	if len(out) == 0 {
		return []string{"user"}
	}
	return out
}
