package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrStaffNotFound      = errors.New("staff member not found")
	ErrInvalidStaffUser   = errors.New("invitee user id is required and cannot be the store owner")
	ErrInvalidStaffRole   = errors.New("invalid staff role")
	ErrInvalidStaffStatus = errors.New("invalid staff status")
	ErrStaffAlreadyActive = errors.New("user is already an active staff member")
	ErrInvalidInvitation  = errors.New("invitation is invalid or has already been used")
)

var validStaffRoles = map[string]bool{
	"manager":  true,
	"cashier":  true,
	"delivery": true,
}

var validStaffStatuses = map[string]bool{
	"invited":   true,
	"active":    true,
	"suspended": true,
}

var staffRolePermissions = map[string][]string{
	"manager":  {"view_orders", "manage_orders", "approve_pickup"},
	"cashier":  {"view_orders", "approve_pickup"},
	"delivery": {"view_orders"},
}

var ownerPermissions = []string{
	"view_orders",
	"manage_orders",
	"approve_pickup",
	"manage_staff",
	"manage_store",
	"manage_verification",
}

type MerchantAccess struct {
	Role        string   `json:"role"`
	IsOwner     bool     `json:"is_owner"`
	Permissions []string `json:"permissions"`
	Allowed     bool     `json:"allowed"`
}

type StaffMember struct {
	ID              string     `json:"id"`
	MerchantID      string     `json:"merchant_id"`
	UserID          string     `json:"user_id"`
	Role            string     `json:"role"`
	Status          string     `json:"status"`
	IsActive        bool       `json:"is_active"`
	InvitedBy       string     `json:"invited_by"`
	InvitationToken string     `json:"invitation_token,omitempty"`
	AcceptedAt      *time.Time `json:"accepted_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	Permissions     []string   `json:"permissions"`
}

// PermissionsForRole expands a store role into the actions future order
// surfaces may check. Owners implicitly hold every store permission.
func PermissionsForRole(role string) []string {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "owner" {
		return append([]string(nil), ownerPermissions...)
	}
	return append([]string(nil), staffRolePermissions[role]...)
}

// HasPermission reports whether a role holds a published store permission.
func HasPermission(role, permission string) bool {
	permission = strings.ToLower(strings.TrimSpace(permission))
	if permission == "" {
		return true
	}
	for _, candidate := range PermissionsForRole(role) {
		if candidate == permission {
			return true
		}
	}
	return false
}

func normalizeStaffRole(role string) string {
	return strings.ToLower(strings.TrimSpace(role))
}

func normalizeStaffStatus(status string) string {
	return strings.ToLower(strings.TrimSpace(status))
}

func newInvitationToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func scanStaff(scanner rowScanner) (*StaffMember, error) {
	member := &StaffMember{}
	var invitationToken sql.NullString
	var acceptedAt sql.NullTime
	err := scanner.Scan(
		&member.ID,
		&member.MerchantID,
		&member.UserID,
		&member.Role,
		&member.Status,
		&member.IsActive,
		&member.InvitedBy,
		&invitationToken,
		&acceptedAt,
		&member.CreatedAt,
		&member.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrStaffNotFound
	}
	if err != nil {
		return nil, err
	}
	if invitationToken.Valid {
		member.InvitationToken = invitationToken.String
	}
	if acceptedAt.Valid {
		value := acceptedAt.Time
		member.AcceptedAt = &value
	}
	member.Permissions = PermissionsForRole(member.Role)
	return member, nil
}

const staffSelect = `
	SELECT id, merchant_id, user_id, role, status, is_active, COALESCE(invited_by, ''),
	       invitation_token, accepted_at, created_at, updated_at
	  FROM merchant_staff`

// GetMerchantForMember returns the private merchant record to its owner or an
// active staff member. The access role is "owner" for the owner and the staff
// role otherwise. A suspended/invited membership grants nothing.
func (s *MerchantService) GetMerchantForMember(ctx context.Context, id, userID string) (*Merchant, string, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT m.id, m.owner_id, m.name, COALESCE(m.description, ''),
		       COALESCE(m.logo_url, ''), COALESCE(m.banner_url, ''),
		       COALESCE(m.phone_number, ''), COALESCE(m.email, ''),
		       COALESCE(m.address, ''), m.is_active, m.verification_status,
		       m.rating, m.review_count, m.created_at, m.updated_at,
		       CASE WHEN m.owner_id = $2 THEN 'owner' ELSE st.role END
		  FROM merchants m
		  LEFT JOIN merchant_staff st
		         ON st.merchant_id = m.id
		        AND st.user_id = $2
		        AND st.status = 'active'
		        AND st.is_active
		 WHERE m.id = $1 AND (m.owner_id = $2 OR st.id IS NOT NULL)`,
		id, userID)
	m := &Merchant{}
	var role string
	err := row.Scan(
		&m.ID, &m.OwnerID, &m.Name, &m.Description, &m.LogoURL, &m.BannerURL,
		&m.PhoneNumber, &m.Email, &m.Address, &m.IsActive, &m.VerificationStatus,
		&m.Rating, &m.ReviewCount, &m.CreatedAt, &m.UpdatedAt, &role,
	)
	if err == sql.ErrNoRows {
		return nil, "", ErrMerchantNotFound
	}
	if err != nil {
		return nil, "", err
	}
	return m, role, nil
}

// CheckMerchantAccess is the service-to-service authorization primitive. The
// caller must be the owner or an active member; the permission check is
// evaluated against the role's published permissions.
func (s *MerchantService) CheckMerchantAccess(ctx context.Context, merchantID, userID, permission string) (*MerchantAccess, error) {
	_, role, err := s.GetMerchantForMember(ctx, merchantID, userID)
	if err != nil {
		return nil, err
	}
	return &MerchantAccess{
		Role:        role,
		IsOwner:     role == "owner",
		Permissions: PermissionsForRole(role),
		Allowed:     HasPermission(role, permission),
	}, nil
}

// GetMerchantsForUser returns owned stores and stores where the user is an
// active staff member. The ordering keeps owned stores first.
func (s *MerchantService) GetMerchantsForUser(ctx context.Context, userID string) ([]Merchant, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.owner_id, m.name, COALESCE(m.description, ''),
		       COALESCE(m.logo_url, ''), COALESCE(m.banner_url, ''),
		       COALESCE(m.phone_number, ''), COALESCE(m.email, ''),
		       COALESCE(m.address, ''), m.is_active, m.verification_status,
		       m.rating, m.review_count, m.created_at, m.updated_at
		  FROM merchants m
		  LEFT JOIN merchant_staff st
		         ON st.merchant_id = m.id
		        AND st.user_id = $1
		        AND st.status = 'active'
		        AND st.is_active
		 WHERE m.owner_id = $1 OR st.id IS NOT NULL
		 ORDER BY (m.owner_id = $1) DESC, m.created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var merchants []Merchant
	for rows.Next() {
		m := Merchant{}
		if err := rows.Scan(
			&m.ID, &m.OwnerID, &m.Name, &m.Description, &m.LogoURL, &m.BannerURL,
			&m.PhoneNumber, &m.Email, &m.Address, &m.IsActive, &m.VerificationStatus,
			&m.Rating, &m.ReviewCount, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return nil, err
		}
		merchants = append(merchants, m)
	}
	return merchants, rows.Err()
}

// InviteStaff creates or refreshes an outstanding invitation for a user. The
// owner is never stored as staff, and an already-active member must be updated
// instead of silently re-invited.
func (s *MerchantService) InviteStaff(ctx context.Context, merchantID, ownerID, inviteeUserID, role string) (*StaffMember, error) {
	role = normalizeStaffRole(role)
	if !validStaffRoles[role] {
		return nil, ErrInvalidStaffRole
	}
	inviteeUserID = strings.TrimSpace(inviteeUserID)
	if inviteeUserID == "" {
		return nil, ErrInvalidStaffUser
	}
	merchant, err := s.GetMerchantForOwner(ctx, merchantID, ownerID)
	if err != nil {
		return nil, err
	}
	if inviteeUserID == merchant.OwnerID {
		return nil, ErrInvalidStaffUser
	}

	token, err := newInvitationToken()
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var existingID, existingStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status FROM merchant_staff
		 WHERE merchant_id = $1 AND user_id = $2
		 FOR UPDATE`, merchantID, inviteeUserID).Scan(&existingID, &existingStatus)
	if err == nil {
		if existingStatus == "active" {
			return nil, ErrStaffAlreadyActive
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE merchant_staff
			   SET role = $3,
			       status = 'invited',
			       is_active = FALSE,
			       invited_by = $4,
			       invitation_token = $5,
			       accepted_at = NULL,
			       updated_at = CURRENT_TIMESTAMP
			 WHERE id = $1 AND merchant_id = $2`,
			existingID, merchantID, role, ownerID, token)
		if err != nil {
			return nil, err
		}
	} else if err == sql.ErrNoRows {
		existingID = uuid.New().String()
		_, err = tx.ExecContext(ctx, `
			INSERT INTO merchant_staff
			    (id, merchant_id, user_id, role, status, permissions, is_active,
			     invited_by, invitation_token)
			VALUES ($1, $2, $3, $4, 'invited', '{}', FALSE, $5, $6)`,
			existingID, merchantID, inviteeUserID, role, ownerID, token)
		if err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}

	member, err := scanStaff(tx.QueryRowContext(ctx, staffSelect+` WHERE id = $1`, existingID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return member, nil
}

// ListStaff is an owner-only read. Invitation tokens are returned so the owner
// can share the one-time acceptance link; tokens disappear after acceptance.
func (s *MerchantService) ListStaff(ctx context.Context, merchantID, ownerID string) ([]StaffMember, error) {
	if _, err := s.GetMerchantForOwner(ctx, merchantID, ownerID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, staffSelect+`
		 WHERE merchant_id = $1
		 ORDER BY CASE status WHEN 'active' THEN 0 WHEN 'invited' THEN 1 ELSE 2 END,
		          created_at ASC`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	members := make([]StaffMember, 0)
	for rows.Next() {
		member, err := scanStaff(rows)
		if err != nil {
			return nil, err
		}
		members = append(members, *member)
	}
	return members, rows.Err()
}

// UpdateStaff changes a member's role and/or active state. Accepted invitations
// can be suspended and reactivated; an owner cannot set an arbitrary status.
func (s *MerchantService) UpdateStaff(ctx context.Context, merchantID, ownerID, staffID, role, status string) (*StaffMember, error) {
	role = normalizeStaffRole(role)
	status = normalizeStaffStatus(status)
	if role == "" && status == "" {
		return nil, ErrInvalidStaffStatus
	}
	if role != "" && !validStaffRoles[role] {
		return nil, ErrInvalidStaffRole
	}
	if status != "" && status != "active" && status != "suspended" {
		return nil, ErrInvalidStaffStatus
	}
	if _, err := s.GetMerchantForOwner(ctx, merchantID, ownerID); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var existingRole, existingStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT role, status FROM merchant_staff
		 WHERE id = $1 AND merchant_id = $2
		 FOR UPDATE`, staffID, merchantID).Scan(&existingRole, &existingStatus)
	if err == sql.ErrNoRows {
		return nil, ErrStaffNotFound
	}
	if err != nil {
		return nil, err
	}

	newRole := existingRole
	if role != "" {
		newRole = role
	}
	newStatus := existingStatus
	if status != "" {
		newStatus = status
	}
	if !validStaffStatuses[newStatus] {
		return nil, ErrInvalidStaffStatus
	}

	member, err := scanStaff(tx.QueryRowContext(ctx, `
		UPDATE merchant_staff
		   SET role = $3,
		       status = $4,
		       is_active = ($4 = 'active'),
		       accepted_at = CASE
		           WHEN $4 = 'active' THEN COALESCE(accepted_at, CURRENT_TIMESTAMP)
		           ELSE accepted_at
		       END,
		       invitation_token = CASE WHEN $4 = 'active' OR $4 = 'suspended' THEN NULL ELSE invitation_token END,
		       updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND merchant_id = $2
		 RETURNING id, merchant_id, user_id, role, status, is_active, COALESCE(invited_by, ''),
		           invitation_token, accepted_at, created_at, updated_at`,
		staffID, merchantID, newRole, newStatus))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return member, nil
}

// AcceptStaffInvitation binds the one-time token to the authenticated user.
// The user id must match the invite, so a forwarded link cannot be accepted by
// a different account.
func (s *MerchantService) AcceptStaffInvitation(ctx context.Context, userID, token string) (*StaffMember, error) {
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	if userID == "" || token == "" {
		return nil, ErrInvalidInvitation
	}
	member, err := scanStaff(s.db.QueryRowContext(ctx, `
		UPDATE merchant_staff
		   SET status = 'active',
		       is_active = TRUE,
		       accepted_at = CURRENT_TIMESTAMP,
		       invitation_token = NULL,
		       updated_at = CURRENT_TIMESTAMP
		 WHERE user_id = $1 AND invitation_token = $2 AND status = 'invited'
		 RETURNING id, merchant_id, user_id, role, status, is_active, COALESCE(invited_by, ''),
		           invitation_token, accepted_at, created_at, updated_at`,
		userID, token))
	if errors.Is(err, ErrStaffNotFound) {
		return nil, ErrInvalidInvitation
	}
	return member, err
}
