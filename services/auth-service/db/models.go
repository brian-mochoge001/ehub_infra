package db

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
)

type UserRoleType string

const (
	UserRoleTypeExecutiveAdmin UserRoleType = "executive_admin"
	UserRoleTypeAdmin          UserRoleType = "admin"
	UserRoleTypeStaff          UserRoleType = "staff"
	UserRoleTypeVendor         UserRoleType = "vendor"
	UserRoleTypeCustomer       UserRoleType = "customer"
	UserRoleTypeDriver         UserRoleType = "driver"
	UserRoleTypeHost           UserRoleType = "host"
	UserRoleTypeC2cSeller      UserRoleType = "c2c_seller"
	UserRoleTypeStoreStaff     UserRoleType = "store_staff"
	UserRoleTypeUser           UserRoleType = "user"
)

func (e *UserRoleType) Scan(src interface{}) error {
	switch s := src.(type) {
	case []byte:
		*e = UserRoleType(s)
	case string:
		*e = UserRoleType(s)
	default:
		return fmt.Errorf("unsupported scan type for UserRoleType: %T", src)
	}
	return nil
}

type NullUserRoleType struct {
	UserRoleType UserRoleType `json:"user_role_type"`
	Valid        bool         `json:"valid"`
}

func (ns *NullUserRoleType) Scan(value interface{}) error {
	if value == nil {
		ns.UserRoleType, ns.Valid = "", false
		return nil
	}
	ns.Valid = true
	return ns.UserRoleType.Scan(value)
}

func (ns NullUserRoleType) Value() (driver.Value, error) {
	if !ns.Valid {
		return nil, nil
	}
	return string(ns.UserRoleType), nil
}

type User struct {
	ID                string         `json:"id"`
	Email             string         `json:"email"`
	PasswordHash      string         `json:"password_hash"`
	FirstName         string         `json:"first_name"`
	LastName          sql.NullString `json:"last_name"`
	DateOfBirth       sql.NullTime   `json:"date_of_birth"`
	PhoneNumber       sql.NullString `json:"phone_number"`
	ProfilePictureUrl sql.NullString `json:"profile_picture_url"`
	IsBlacklisted     sql.NullBool   `json:"is_blacklisted"`
	StatusNotes       sql.NullString `json:"status_notes"`
	CreatedAt         sql.NullTime   `json:"created_at"`
	UpdatedAt         sql.NullTime   `json:"updated_at"`
}

type UserRole struct {
	UserID string       `json:"user_id"`
	Role   UserRoleType `json:"role"`
}

type AssignRoleToUserParams struct {
	UserID string       `json:"user_id"`
	Role   UserRoleType `json:"role"`
}

type CreateUserParams struct {
	ID                string         `json:"id"`
	Email             string         `json:"email"`
	PasswordHash      string         `json:"password_hash"`
	FirstName         string         `json:"first_name"`
	LastName          sql.NullString `json:"last_name"`
	DateOfBirth       sql.NullTime   `json:"date_of_birth"`
	PhoneNumber       sql.NullString `json:"phone_number"`
	ProfilePictureUrl sql.NullString `json:"profile_picture_url"`
}
