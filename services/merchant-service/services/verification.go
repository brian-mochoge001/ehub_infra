package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrDocumentNotFound     = errors.New("document not found")
	ErrInvalidDocument      = errors.New("invalid document")
	ErrVerificationNotReady = errors.New("verification is not ready to submit")
)

var validDocumentTypes = map[string]bool{
	"id_proof":         true,
	"business_license": true,
	"tax_certificate":  true,
	"permit":           true,
	"other":            true,
}

var validDocumentStatuses = map[string]bool{
	"pending":  true,
	"verified": true,
	"rejected": true,
}

var reviewableVerificationStatuses = []string{
	"pending",
	"under_review",
	"documents_requested",
	"document_verified",
	"rejected",
}

type VerificationLog struct {
	ID         string    `json:"id"`
	MerchantID string    `json:"merchant_id"`
	ActorID    string    `json:"actor_id"`
	OldStatus  string    `json:"old_status"`
	NewStatus  string    `json:"new_status"`
	Reason     string    `json:"reason"`
	CreatedAt  time.Time `json:"created_at"`
}

type VerificationQueueItem struct {
	Merchant              Merchant  `json:"merchant"`
	DocumentCount         int       `json:"document_count"`
	PendingDocumentCount  int       `json:"pending_document_count"`
	VerifiedDocumentCount int       `json:"verified_document_count"`
	RejectedDocumentCount int       `json:"rejected_document_count"`
	LastDocumentAt        time.Time `json:"last_document_at"`
}

type VerificationReview struct {
	Merchant     *Merchant
	Documents    []Document
	Capabilities []Capability
	Logs         []VerificationLog
}

type rowScanner interface {
	Scan(dest ...any) error
}

func normalizeDocumentType(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func validDocumentURL(raw string) bool {
	if len(raw) == 0 || len(raw) > 2048 {
		return false
	}
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || parsed.Host == "" {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

func scanDocument(scanner rowScanner) (*Document, error) {
	document := &Document{}
	var notes sql.NullString
	var verifiedAt sql.NullTime
	err := scanner.Scan(
		&document.ID,
		&document.MerchantID,
		&document.Type,
		&document.URL,
		&document.Status,
		&notes,
		&document.ReviewedBy,
		&verifiedAt,
		&document.CreatedAt,
		&document.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	if notes.Valid {
		document.ReviewNotes = &notes.String
	}
	if verifiedAt.Valid {
		value := verifiedAt.Time
		document.VerifiedAt = &value
	}
	return document, nil
}

// AddDocument stores a reference to an owner-supplied verification document.
// The service stores the URL only; object storage and signed uploads are a
// separate infrastructure concern.
func (s *MerchantService) AddDocument(ctx context.Context, merchantID, ownerID, documentType, documentURL string) (*Document, error) {
	documentType = normalizeDocumentType(documentType)
	if !validDocumentTypes[documentType] {
		return nil, ErrInvalidDocument
	}
	documentURL = strings.TrimSpace(documentURL)
	if !validDocumentURL(documentURL) {
		return nil, ErrInvalidDocument
	}
	if _, err := s.GetMerchantForOwner(ctx, merchantID, ownerID); err != nil {
		return nil, err
	}

	id := uuid.New().String()
	return scanDocument(s.db.QueryRowContext(ctx, `
		INSERT INTO merchant_documents (id, merchant_id, type, url, status)
		VALUES ($1, $2, $3::document_type, $4, 'pending')
		RETURNING id, merchant_id, type::text, url, status, review_notes,
		          reviewed_by, verified_at, created_at, updated_at`,
		id, merchantID, documentType, documentURL,
	))
}

// ListDocumentsForOwner returns the owner's own evidence only. The merchant
// ownership check prevents a caller from probing another store's review state.
func (s *MerchantService) ListDocumentsForOwner(ctx context.Context, merchantID, ownerID string) ([]Document, error) {
	if _, err := s.GetMerchantForOwner(ctx, merchantID, ownerID); err != nil {
		return nil, err
	}
	return s.listDocuments(ctx, merchantID)
}

// ListDocumentsForAdmin is used by the admin review detail. The gRPC and HTTP
// callers must require the admin role before invoking it.
func (s *MerchantService) ListDocumentsForAdmin(ctx context.Context, merchantID string) ([]Document, error) {
	if _, err := s.GetMerchantByID(ctx, merchantID); err != nil {
		return nil, err
	}
	return s.listDocuments(ctx, merchantID)
}

func (s *MerchantService) listDocuments(ctx context.Context, merchantID string) ([]Document, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, merchant_id, type::text, url, status, review_notes,
		       reviewed_by, verified_at, created_at, updated_at
		  FROM merchant_documents
		 WHERE merchant_id = $1
		 ORDER BY created_at DESC, id DESC`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	documents := make([]Document, 0)
	for rows.Next() {
		document, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		documents = append(documents, *document)
	}
	return documents, rows.Err()
}

// ReviewDocument records an admin decision on one document. It does not change
// the merchant's verification status; the reviewer makes that decision
// explicitly so a single rejected document cannot silently approve a store.
func (s *MerchantService) ReviewDocument(ctx context.Context, merchantID, documentID, reviewerID, status, notes string) (*Document, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if !validDocumentStatuses[status] {
		return nil, ErrInvalidStatus
	}
	notes = strings.TrimSpace(notes)
	if len(notes) > 2000 {
		return nil, ErrInvalidDocument
	}
	var reviewNotes any
	if notes != "" {
		reviewNotes = notes
	}

	return scanDocument(s.db.QueryRowContext(ctx, `
		UPDATE merchant_documents
		   SET status = $3,
		       review_notes = $4,
		       reviewed_by = $5,
		       verified_at = CASE WHEN $3 = 'verified' THEN CURRENT_TIMESTAMP ELSE NULL END,
		       updated_at = CURRENT_TIMESTAMP
		 WHERE merchant_id = $1 AND id = $2
		 RETURNING id, merchant_id, type::text, url, status, review_notes,
		           reviewed_by, verified_at, created_at, updated_at`,
		merchantID, documentID, status, reviewNotes, reviewerID,
	))
}

// SubmitVerification moves an owner's store into the admin queue. A store can
// only be submitted from a state the owner is allowed to act on, and it must
// have at least one document on file.
func (s *MerchantService) SubmitVerification(ctx context.Context, merchantID, ownerID string) (*Merchant, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var oldStatus string
	if err := tx.QueryRowContext(ctx, `
		SELECT verification_status::text
		  FROM merchants
		 WHERE id = $1 AND owner_id = $2
		 FOR UPDATE`, merchantID, ownerID).Scan(&oldStatus); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrMerchantNotFound
		}
		return nil, err
	}

	switch oldStatus {
	case "pending", "documents_requested", "rejected":
	default:
		return nil, ErrVerificationNotReady
	}

	var documentCount int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM merchant_documents WHERE merchant_id = $1`, merchantID).Scan(&documentCount); err != nil {
		return nil, err
	}
	if documentCount == 0 {
		return nil, ErrVerificationNotReady
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE merchants
		   SET verification_status = 'under_review',
		       updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1`, merchantID); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO merchant_verification_logs (id, merchant_id, actor_id, old_status, new_status, reason)
		VALUES ($1, $2, $3, $4::merchant_verification_status, 'under_review', $5)`,
		uuid.New().String(), merchantID, ownerID, oldStatus, "Owner submitted verification documents"); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetMerchantByID(ctx, merchantID)
}

// ListVerificationQueue returns the admin queue. An empty status means the
// reviewable states; "all" explicitly includes approved and suspended stores.
func (s *MerchantService) ListVerificationQueue(ctx context.Context, status, query string, limit, offset int) ([]VerificationQueueItem, int, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && status != "all" && !validVerificationStatuses[status] {
		return nil, 0, ErrInvalidStatus
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	where := make([]string, 0, 3)
	args := make([]any, 0, 6)
	if status == "" {
		// The list is fixed in code, so build the enum literal safely.
		where = append(where, fmt.Sprintf(
			"m.verification_status IN (%s)",
			"'"+strings.Join(reviewableVerificationStatuses, "','")+"'",
		))
	} else if status != "all" {
		args = append(args, status)
		where = append(where, fmt.Sprintf("m.verification_status = $%d::merchant_verification_status", len(args)))
	}
	if query = strings.TrimSpace(query); query != "" {
		args = append(args, "%"+query+"%")
		position := len(args)
		where = append(where, fmt.Sprintf(
			"(m.name ILIKE $%d OR COALESCE(m.email, '') ILIKE $%d OR COALESCE(m.phone_number, '') ILIKE $%d OR m.owner_id ILIKE $%d)",
			position, position, position, position,
		))
	}
	whereSQL := "TRUE"
	if len(where) > 0 {
		whereSQL = strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM merchants m WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	dataArgs := append([]any{}, args...)
	dataArgs = append(dataArgs, limit, offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT m.id, m.owner_id, m.name, COALESCE(m.description, ''),
		       COALESCE(m.logo_url, ''), COALESCE(m.banner_url, ''),
		       COALESCE(m.phone_number, ''), COALESCE(m.email, ''),
		       COALESCE(m.address, ''), m.is_active, m.verification_status::text,
		       m.rating, m.review_count, m.created_at, m.updated_at,
		       COUNT(d.id)::int,
		       COUNT(d.id) FILTER (WHERE d.status = 'pending')::int,
		       COUNT(d.id) FILTER (WHERE d.status = 'verified')::int,
		       COUNT(d.id) FILTER (WHERE d.status = 'rejected')::int,
		       COALESCE(MAX(d.created_at), m.updated_at)
		  FROM merchants m
		  LEFT JOIN merchant_documents d ON d.merchant_id = m.id
		 WHERE %s
		 GROUP BY m.id
		 ORDER BY CASE WHEN m.verification_status IN ('under_review', 'pending') THEN 0 ELSE 1 END,
		          m.updated_at DESC
		 LIMIT $%d OFFSET $%d`, whereSQL, len(args)+1, len(args)+2), dataArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]VerificationQueueItem, 0)
	for rows.Next() {
		item := VerificationQueueItem{}
		if err := rows.Scan(
			&item.Merchant.ID,
			&item.Merchant.OwnerID,
			&item.Merchant.Name,
			&item.Merchant.Description,
			&item.Merchant.LogoURL,
			&item.Merchant.BannerURL,
			&item.Merchant.PhoneNumber,
			&item.Merchant.Email,
			&item.Merchant.Address,
			&item.Merchant.IsActive,
			&item.Merchant.VerificationStatus,
			&item.Merchant.Rating,
			&item.Merchant.ReviewCount,
			&item.Merchant.CreatedAt,
			&item.Merchant.UpdatedAt,
			&item.DocumentCount,
			&item.PendingDocumentCount,
			&item.VerifiedDocumentCount,
			&item.RejectedDocumentCount,
			&item.LastDocumentAt,
		); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

// GetVerificationReview is the admin detail read: merchant PII, all documents,
// capabilities and the append-only status audit.
func (s *MerchantService) GetVerificationReview(ctx context.Context, merchantID string) (*VerificationReview, error) {
	merchant, err := s.GetMerchantByID(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	documents, err := s.listDocuments(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	capabilities, err := s.listCapabilitiesByMerchant(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	logs, err := s.listVerificationLogs(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	return &VerificationReview{
		Merchant:     merchant,
		Documents:    documents,
		Capabilities: capabilities,
		Logs:         logs,
	}, nil
}

func (s *MerchantService) listCapabilitiesByMerchant(ctx context.Context, merchantID string) ([]Capability, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, merchant_id, service_type, status, reviewed_by, reviewed_at, review_note, created_at
		  FROM merchant_capabilities
		 WHERE merchant_id = $1
		 ORDER BY created_at`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	capabilities := make([]Capability, 0)
	for rows.Next() {
		capability := Capability{}
		if err := rows.Scan(
			&capability.ID,
			&capability.MerchantID,
			&capability.ServiceType,
			&capability.Status,
			&capability.ReviewedBy,
			&capability.ReviewedAt,
			&capability.ReviewNote,
			&capability.CreatedAt,
		); err != nil {
			return nil, err
		}
		capabilities = append(capabilities, capability)
	}
	return capabilities, rows.Err()
}

func (s *MerchantService) listVerificationLogs(ctx context.Context, merchantID string) ([]VerificationLog, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, merchant_id, actor_id, COALESCE(old_status::text, ''),
		       new_status::text, COALESCE(reason, ''), created_at
		  FROM merchant_verification_logs
		 WHERE merchant_id = $1
		 ORDER BY created_at DESC`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	logs := make([]VerificationLog, 0)
	for rows.Next() {
		entry := VerificationLog{}
		if err := rows.Scan(
			&entry.ID,
			&entry.MerchantID,
			&entry.ActorID,
			&entry.OldStatus,
			&entry.NewStatus,
			&entry.Reason,
			&entry.CreatedAt,
		); err != nil {
			return nil, err
		}
		logs = append(logs, entry)
	}
	return logs, rows.Err()
}
