package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrMerchantNotFound   = errors.New("merchant not found")
	ErrCapabilityNotFound = errors.New("capability not found")
	ErrInvalidStatus      = errors.New("invalid status")
)

var validVerificationStatuses = map[string]bool{
	"pending":             true,
	"under_review":        true,
	"documents_requested": true,
	"document_verified":   true,
	"approved":            true,
	"rejected":            true,
	"suspended":           true,
}

var validCapabilityStatuses = map[string]bool{
	"pending":   true,
	"active":    true,
	"suspended": true,
}

type Merchant struct {
	ID                 string    `json:"id"`
	OwnerID            string    `json:"owner_id"`
	Name               string    `json:"name"`
	Description        string    `json:"description"`
	LogoURL            string    `json:"logo_url"`
	BannerURL          string    `json:"banner_url"`
	PhoneNumber        string    `json:"phone_number"`
	Email              string    `json:"email"`
	Address            string    `json:"address"`
	IsActive           bool      `json:"is_active"`
	VerificationStatus string    `json:"verification_status"`
	Rating             float64   `json:"rating"`
	ReviewCount        int       `json:"review_count"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type Capability struct {
	ID          string     `json:"id"`
	MerchantID  string     `json:"merchant_id"`
	ServiceType string     `json:"service_type"`
	Status      string     `json:"status"`
	ReviewedBy  string     `json:"reviewed_by"`
	ReviewedAt  *time.Time `json:"reviewed_at"`
	ReviewNote  string     `json:"review_note"`
	CreatedAt   time.Time  `json:"created_at"`
}

type Document struct {
	ID          string     `json:"id"`
	MerchantID  string     `json:"merchant_id"`
	Type        string     `json:"type"`
	URL         string     `json:"url"`
	Status      string     `json:"status"`
	ReviewNotes *string    `json:"review_notes"`
	ReviewedBy  string     `json:"reviewed_by"`
	VerifiedAt  *time.Time `json:"verified_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type MerchantService struct {
	db *sql.DB
}

func NewMerchantService(db *sql.DB) *MerchantService {
	return &MerchantService{db: db}
}

func (s *MerchantService) RegisterMerchant(ctx context.Context, ownerID, name, description, logoURL, bannerURL, phoneNumber, email, address string) (*Merchant, error) {
	id := uuid.New().String()
	query := `
		INSERT INTO merchants (id, owner_id, name, description, logo_url, banner_url, phone_number, email, address, verification_status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'pending')
		RETURNING id, owner_id, name, COALESCE(description, ''), COALESCE(logo_url, ''), COALESCE(banner_url, ''), COALESCE(phone_number, ''), COALESCE(email, ''), COALESCE(address, ''), is_active, verification_status, rating, review_count, created_at, updated_at
	`
	m := &Merchant{}
	err := s.db.QueryRowContext(ctx, query, id, ownerID, name, description, logoURL, bannerURL, phoneNumber, email, address).Scan(
		&m.ID, &m.OwnerID, &m.Name, &m.Description, &m.LogoURL, &m.BannerURL, &m.PhoneNumber, &m.Email, &m.Address, &m.IsActive, &m.VerificationStatus, &m.Rating, &m.ReviewCount, &m.CreatedAt, &m.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (s *MerchantService) GetMerchantByID(ctx context.Context, id string) (*Merchant, error) {
	query := `
		SELECT id, owner_id, name, COALESCE(description, ''), COALESCE(logo_url, ''), COALESCE(banner_url, ''), COALESCE(phone_number, ''), COALESCE(email, ''), COALESCE(address, ''), is_active, verification_status, rating, review_count, created_at, updated_at
		FROM merchants WHERE id = $1
	`
	m := &Merchant{}
	err := s.db.QueryRowContext(ctx, query, id).Scan(
		&m.ID, &m.OwnerID, &m.Name, &m.Description, &m.LogoURL, &m.BannerURL, &m.PhoneNumber, &m.Email, &m.Address, &m.IsActive, &m.VerificationStatus, &m.Rating, &m.ReviewCount, &m.CreatedAt, &m.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrMerchantNotFound
	}
	return m, err
}

// GetMerchantForOwner returns the private merchant record only to its owner.
// The query scopes by owner so a caller cannot distinguish a missing merchant
// from one owned by somebody else.
func (s *MerchantService) GetMerchantForOwner(ctx context.Context, id, ownerID string) (*Merchant, error) {
	query := `
		SELECT id, owner_id, name, COALESCE(description, ''), COALESCE(logo_url, ''), COALESCE(banner_url, ''), COALESCE(phone_number, ''), COALESCE(email, ''), COALESCE(address, ''), is_active, verification_status, rating, review_count, created_at, updated_at
		FROM merchants WHERE id = $1 AND owner_id = $2
	`
	m := &Merchant{}
	err := s.db.QueryRowContext(ctx, query, id, ownerID).Scan(
		&m.ID, &m.OwnerID, &m.Name, &m.Description, &m.LogoURL, &m.BannerURL, &m.PhoneNumber, &m.Email, &m.Address, &m.IsActive, &m.VerificationStatus, &m.Rating, &m.ReviewCount, &m.CreatedAt, &m.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrMerchantNotFound
	}
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (s *MerchantService) GetMerchantsByOwnerID(ctx context.Context, ownerID string) ([]Merchant, error) {
	query := `
		SELECT id, owner_id, name, COALESCE(description, ''), COALESCE(logo_url, ''), COALESCE(banner_url, ''), COALESCE(phone_number, ''), COALESCE(email, ''), COALESCE(address, ''), is_active, verification_status, rating, review_count, created_at, updated_at
		FROM merchants WHERE owner_id = $1
	`
	rows, err := s.db.QueryContext(ctx, query, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var merchants []Merchant
	for rows.Next() {
		m := Merchant{}
		if err := rows.Scan(&m.ID, &m.OwnerID, &m.Name, &m.Description, &m.LogoURL, &m.BannerURL, &m.PhoneNumber, &m.Email, &m.Address, &m.IsActive, &m.VerificationStatus, &m.Rating, &m.ReviewCount, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		merchants = append(merchants, m)
	}
	return merchants, nil
}

func (s *MerchantService) EnrollCapability(ctx context.Context, merchantID, ownerID, serviceType string) (*Capability, error) {
	serviceType = strings.ToLower(strings.TrimSpace(serviceType))
	if serviceType == "" {
		return nil, ErrInvalidStatus
	}
	if _, err := s.GetMerchantForOwner(ctx, merchantID, ownerID); err != nil {
		return nil, err
	}
	id := uuid.New().String()
	query := `
		INSERT INTO merchant_capabilities (id, merchant_id, service_type, status)
		VALUES ($1, $2, $3, 'pending')
		ON CONFLICT (merchant_id, service_type) DO UPDATE SET updated_at = CURRENT_TIMESTAMP
		RETURNING id, merchant_id, service_type, status, reviewed_by, reviewed_at, review_note, created_at
	`
	c := &Capability{}
	err := s.db.QueryRowContext(ctx, query, id, merchantID, serviceType).Scan(
		&c.ID, &c.MerchantID, &c.ServiceType, &c.Status,
		&c.ReviewedBy, &c.ReviewedAt, &c.ReviewNote, &c.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (s *MerchantService) ListCapabilities(ctx context.Context, merchantID, userID string) ([]Capability, error) {
	if _, _, err := s.GetMerchantForMember(ctx, merchantID, userID); err != nil {
		return nil, err
	}
	query := `
		SELECT id, merchant_id, service_type, status, reviewed_by, reviewed_at, review_note, created_at
		  FROM merchant_capabilities
		 WHERE merchant_id = $1
		 ORDER BY created_at`
	rows, err := s.db.QueryContext(ctx, query, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var caps []Capability
	for rows.Next() {
		c := Capability{}
		if err := rows.Scan(
			&c.ID, &c.MerchantID, &c.ServiceType, &c.Status,
			&c.ReviewedBy, &c.ReviewedAt, &c.ReviewNote, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		caps = append(caps, c)
	}
	return caps, rows.Err()
}

// UpdateCapabilityStatus is an admin operation. It is the approval gate that
// makes an enrolled mini-service usable; the Estay service checks for an
// active `estay` capability before it lets a host publish.
func (s *MerchantService) UpdateCapabilityStatus(ctx context.Context, merchantID, serviceType, newStatus, reviewerID, note string) (*Capability, error) {
	newStatus = strings.ToLower(strings.TrimSpace(newStatus))
	if !validCapabilityStatuses[newStatus] {
		return nil, ErrInvalidStatus
	}
	serviceType = strings.ToLower(strings.TrimSpace(serviceType))
	if serviceType == "" {
		return nil, ErrInvalidStatus
	}
	c := &Capability{}
	err := s.db.QueryRowContext(ctx, `
		UPDATE merchant_capabilities
		   SET status = $3,
		       reviewed_by = $4,
		       reviewed_at = CURRENT_TIMESTAMP,
		       review_note = $5,
		       updated_at = CURRENT_TIMESTAMP
		 WHERE merchant_id = $1 AND service_type = $2
		 RETURNING id, merchant_id, service_type, status, reviewed_by, reviewed_at, review_note, created_at`,
		merchantID, serviceType, newStatus, reviewerID, note,
	).Scan(
		&c.ID, &c.MerchantID, &c.ServiceType, &c.Status,
		&c.ReviewedBy, &c.ReviewedAt, &c.ReviewNote, &c.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrCapabilityNotFound
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (s *MerchantService) UpdateStatus(ctx context.Context, merchantID, actorID, newStatus, reason string) error {
	newStatus = strings.ToLower(strings.TrimSpace(newStatus))
	if !validVerificationStatuses[newStatus] {
		return ErrInvalidStatus
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var oldStatus string
	if err := tx.QueryRowContext(ctx, `SELECT verification_status FROM merchants WHERE id = $1 FOR UPDATE`, merchantID).Scan(&oldStatus); err != nil {
		if err == sql.ErrNoRows {
			return ErrMerchantNotFound
		}
		return err
	}

	if _, err := tx.ExecContext(ctx, `UPDATE merchants SET verification_status = $1, updated_at = CURRENT_TIMESTAMP WHERE id = $2`, newStatus, merchantID); err != nil {
		return err
	}

	logID := uuid.New().String()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO merchant_verification_logs (id, merchant_id, actor_id, old_status, new_status, reason)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, logID, merchantID, actorID, oldStatus, newStatus, reason); err != nil {
		return err
	}

	return tx.Commit()
}
