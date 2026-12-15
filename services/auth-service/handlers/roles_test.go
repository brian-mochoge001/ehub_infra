package handlers

import (
	"reflect"
	"testing"
)

func TestIsAllowedRole(t *testing.T) {
	if !IsAllowedRole("driver") {
		t.Fatal("driver should be a valid role")
	}

	if !IsAllowedRole("admin") {
		t.Fatal("admin should be a valid role")
	}

	if IsAllowedRole("super_admin") {
		t.Fatal("super_admin should not be accepted")
	}
}

func TestIsSelfAssignableRole(t *testing.T) {
	for _, role := range []string{"user", "customer", "vendor", "driver", "host", "c2c_seller", " DRIVER "} {
		if !IsSelfAssignableRole(role) {
			t.Fatalf("%q should be self-assignable", role)
		}
	}
	for _, role := range []string{"admin", "executive_admin", "staff", "store_staff", " ADMIN "} {
		if IsSelfAssignableRole(role) {
			t.Fatalf("%q must not be self-assignable", role)
		}
	}
}

func TestNormalizeRoles(t *testing.T) {
	roles := NormalizeRoles([]string{" driver ", "admin", "", "vendor", "  customer  "})
	want := []string{"driver", "admin", "vendor", "customer"}

	if !reflect.DeepEqual(roles, want) {
		t.Fatalf("NormalizeRoles() = %#v, want %#v", roles, want)
	}
}
