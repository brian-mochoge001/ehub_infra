package services

import (
	"strings"
	"testing"
)

func TestPermissionsForRole(t *testing.T) {
	tests := []struct {
		role string
		want []string
	}{
		{role: "owner", want: ownerPermissions},
		{role: "manager", want: staffRolePermissions["manager"]},
		{role: "cashier", want: staffRolePermissions["cashier"]},
		{role: "delivery", want: staffRolePermissions["delivery"]},
		{role: "unknown", want: nil},
	}

	for _, test := range tests {
		t.Run(test.role, func(t *testing.T) {
			got := PermissionsForRole(test.role)
			if len(got) != len(test.want) {
				t.Fatalf("permissions = %v, want %v", got, test.want)
			}
			for i := range got {
				if got[i] != test.want[i] {
					t.Fatalf("permissions = %v, want %v", got, test.want)
				}
			}
		})
	}
}

func TestPermissionsForRoleDoesNotAliasSharedSlice(t *testing.T) {
	got := PermissionsForRole("manager")
	if len(got) == 0 {
		t.Fatal("manager should have permissions")
	}
	got[0] = "mutated"
	if staffRolePermissions["manager"][0] == "mutated" {
		t.Fatal("PermissionsForRole returned the shared backing slice")
	}
	if PermissionsForRole("owner")[0] == "mutated" {
		t.Fatal("owner permissions should not be mutable across calls")
	}
}

func TestHasPermission(t *testing.T) {
	tests := []struct {
		role       string
		permission string
		want       bool
	}{
		{role: "owner", permission: "manage_staff", want: true},
		{role: "manager", permission: "manage_orders", want: true},
		{role: "manager", permission: "approve_pickup", want: true},
		{role: "cashier", permission: "manage_orders", want: false},
		{role: "cashier", permission: "approve_pickup", want: true},
		{role: "delivery", permission: "view_orders", want: true},
		{role: "delivery", permission: "approve_pickup", want: false},
		{role: "manager", permission: "", want: true},
		{role: "unknown", permission: "view_orders", want: false},
	}
	for _, test := range tests {
		t.Run(test.role+"/"+test.permission, func(t *testing.T) {
			if got := HasPermission(test.role, test.permission); got != test.want {
				t.Fatalf("HasPermission(%q, %q) = %v, want %v", test.role, test.permission, got, test.want)
			}
		})
	}
}

func TestNewInvitationTokenIsOpaqueAndUnique(t *testing.T) {
	first, err := newInvitationToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := newInvitationToken()
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("two invitations received the same token")
	}
	if len(first) < 32 || strings.Contains(first, " ") {
		t.Fatalf("token is not a usable opaque value: %q", first)
	}
}
