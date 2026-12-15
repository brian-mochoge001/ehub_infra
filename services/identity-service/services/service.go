package services

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"ehub/identity/storage"

	"github.com/lib/pq"
)

type ProfileSource interface {
	GetProfile(ctx context.Context, userID string) (AccountProfile, error)
}

type Service struct {
	db       *sql.DB
	store    storage.Store
	pepper   string
	profiles ProfileSource
	now      func() time.Time
}

func New(db *sql.DB, store storage.Store, pepper string, profiles ProfileSource) *Service {
	return &Service{
		db:       db,
		store:    store,
		pepper:   pepper,
		profiles: profiles,
		now:      time.Now,
	}
}

func (s *Service) UploadEvidence(ctx context.Context, userID, kind, contentType string, content []byte) (Evidence, error) {
	userID = strings.TrimSpace(userID)
	normalizedKind, err := NormalizeEvidenceKind(kind)
	if err != nil {
		return Evidence{}, err
	}
	contentType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if !allowedEvidenceType(contentType) {
		return Evidence{}, fmt.Errorf("%w: content type must be image/jpeg, image/png or image/webp", ErrInvalidInput)
	}
	if userID == "" || len(content) == 0 || len(content) > 5<<20 {
		return Evidence{}, fmt.Errorf("%w: evidence must be between 1 byte and 5MB", ErrInvalidInput)
	}

	key, err := s.store.Save(content)
	if err != nil {
		return Evidence{}, fmt.Errorf("save evidence: %w", err)
	}
	sum := sha256.Sum256(content)
	var evidence Evidence
	var deletedAt sql.NullTime
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO identity.evidence (user_id, kind, storage_key, content_type, byte_size, sha256)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, user_id, COALESCE(verification_id, ''), kind, content_type,
		          byte_size, sha256, created_at, deleted_at`,
		userID, normalizedKind, key, contentType, len(content), hex.EncodeToString(sum[:]),
	).Scan(
		&evidence.ID, &evidence.UserID, &evidence.VerificationID, &evidence.Kind,
		&evidence.ContentType, &evidence.ByteSize, &evidence.SHA256,
		&evidence.CreatedAt, &deletedAt,
	)
	evidence.DeletedAt = nullableTime(deletedAt)
	if err != nil {
		_ = s.store.Delete(key)
		return Evidence{}, fmt.Errorf("store evidence metadata: %w", err)
	}
	return evidence, nil
}

func (s *Service) SubmitVerification(ctx context.Context, userID string, input SubmitInput) (Verification, error) {
	userID = strings.TrimSpace(userID)
	documentType, err := NormalizeDocumentType(input.DocumentType)
	if err != nil {
		return Verification{}, err
	}
	consentVersion := strings.TrimSpace(input.ConsentVersion)
	if consentVersion == "" {
		return Verification{}, fmt.Errorf("%w: consent_version is required", ErrInvalidInput)
	}
	profile, err := s.profiles.GetProfile(ctx, userID)
	if err != nil {
		return Verification{}, fmt.Errorf("load account profile: %w", err)
	}
	if strings.TrimSpace(profile.FirstName) == "" || strings.EqualFold(strings.TrimSpace(profile.FirstName), "user") {
		return Verification{}, ErrProfileIncomplete
	}
	accountName := profile.FullName()

	frontID := strings.TrimSpace(input.FrontEvidenceID)
	selfieID := strings.TrimSpace(input.SelfieEvidenceID)
	backID := strings.TrimSpace(input.BackEvidenceID)
	if frontID == "" || selfieID == "" {
		return Verification{}, ErrEvidenceMissing
	}
	if documentType == DocumentNationalID && backID == "" {
		return Verification{}, fmt.Errorf("%w: the back of the national ID is required", ErrEvidenceMissing)
	}
	expected := map[string]string{
		frontID:  EvidenceFront,
		selfieID: EvidenceSelfie,
	}
	if backID != "" {
		expected[backID] = EvidenceBack
	}
	if len(expected) != 3 && backID == "" {
		// front and selfie are distinct; a duplicate id would have collapsed the
		// map and must be rejected.
		if frontID == selfieID {
			return Verification{}, fmt.Errorf("%w: front and selfie evidence must be distinct", ErrInvalidInput)
		}
	}
	if frontID == selfieID || frontID == backID || selfieID == backID {
		return Verification{}, fmt.Errorf("%w: evidence ids must be distinct", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Verification{}, fmt.Errorf("begin verification: %w", err)
	}
	defer tx.Rollback()

	var openID string
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM identity.verifications
		WHERE user_id = $1 AND status IN ('pending', 'processing')
		LIMIT 1 FOR UPDATE`, userID).Scan(&openID)
	if err == nil {
		return Verification{}, ErrVerificationOpen
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Verification{}, fmt.Errorf("check open verification: %w", err)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, kind FROM identity.evidence
		WHERE user_id = $1 AND id = ANY($2) AND verification_id IS NULL AND deleted_at IS NULL
		FOR UPDATE`, userID, pq.Array(keysOf(expected)))
	if err != nil {
		return Verification{}, fmt.Errorf("load evidence: %w", err)
	}
	found := make(map[string]string)
	for rows.Next() {
		var id, kind string
		if err := rows.Scan(&id, &kind); err != nil {
			rows.Close()
			return Verification{}, err
		}
		found[id] = kind
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Verification{}, err
	}
	rows.Close()
	if len(found) != len(expected) {
		return Verification{}, ErrEvidenceInvalid
	}
	for id, wantKind := range expected {
		if found[id] != wantKind {
			return Verification{}, ErrEvidenceInvalid
		}
	}

	var verificationID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO identity.verifications
		    (user_id, status, document_type, account_full_name, consent_version,
		     consent_at, provider, created_at, updated_at)
		VALUES ($1, 'pending', $2, $3, $4, CURRENT_TIMESTAMP, $5,
		        CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		RETURNING id`,
		userID, documentType, accountName, consentVersion, ProviderManual,
	).Scan(&verificationID)
	if err != nil {
		return Verification{}, fmt.Errorf("create verification: %w", err)
	}
	verification, err := scanVerification(tx.QueryRowContext(ctx,
		verificationSelect+` WHERE id = $1`, verificationID))
	if err != nil {
		return Verification{}, fmt.Errorf("reload verification: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE identity.evidence SET verification_id = $2
		WHERE user_id = $1 AND id = ANY($3) AND verification_id IS NULL`,
		userID, verification.ID, pq.Array(keysOf(expected)))
	if err != nil {
		return Verification{}, fmt.Errorf("link evidence: %w", err)
	}

	if err := insertEvent(ctx, tx, verification.ID, userID, "submitted", ""); err != nil {
		return Verification{}, err
	}
	if err := tx.Commit(); err != nil {
		return Verification{}, fmt.Errorf("commit verification: %w", err)
	}
	return verification, nil
}

func (s *Service) GetMyVerification(ctx context.Context, userID string) (Verification, error) {
	return scanVerification(s.db.QueryRowContext(ctx,
		verificationSelect+` WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1`, strings.TrimSpace(userID)))
}

func (s *Service) CancelMyVerification(ctx context.Context, userID string) (Verification, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Verification{}, fmt.Errorf("begin cancellation: %w", err)
	}
	defer tx.Rollback()

	verification, err := scanVerification(tx.QueryRowContext(ctx,
		verificationSelect+` WHERE user_id = $1 AND status IN ('pending', 'processing')
		ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, strings.TrimSpace(userID)))
	if errors.Is(err, sql.ErrNoRows) {
		return Verification{}, ErrNotFound
	}
	if err != nil {
		return Verification{}, err
	}
	keys, err := evidenceKeys(ctx, tx, verification.ID)
	if err != nil {
		return Verification{}, err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE identity.verifications
		SET status = 'cancelled', updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, verification.ID)
	if err != nil {
		return Verification{}, fmt.Errorf("cancel verification: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE identity.evidence SET deleted_at = CURRENT_TIMESTAMP
		WHERE verification_id = $1 AND deleted_at IS NULL`, verification.ID)
	if err != nil {
		return Verification{}, fmt.Errorf("mark evidence deleted: %w", err)
	}
	if err := insertEvent(ctx, tx, verification.ID, strings.TrimSpace(userID), "cancelled", ""); err != nil {
		return Verification{}, err
	}
	verification.Status = StatusCancelled
	if err := tx.Commit(); err != nil {
		return Verification{}, fmt.Errorf("commit cancellation: %w", err)
	}
	deleteFiles(s.store, keys)
	return verification, nil
}

func (s *Service) DeleteMyIdentity(ctx context.Context, userID string) error {
	userID = strings.TrimSpace(userID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT storage_key FROM identity.evidence WHERE user_id = $1`, userID)
	if err != nil {
		return fmt.Errorf("load evidence keys: %w", err)
	}
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if _, err := tx.ExecContext(ctx, `DELETE FROM identity.evidence WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("delete evidence rows: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM identity.verifications WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("delete verification rows: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit identity deletion: %w", err)
	}
	deleteFiles(s.store, keys)
	return nil
}

// SweepUnlinkedEvidence expires uploads that were never attached to a
// verification. Evidence must not remain readable indefinitely just because a
// user abandoned the form after picking an image. The UPDATE and RETURNING are
// one statement, so evidence linked by a concurrent submission is not marked.
func (s *Service) SweepUnlinkedEvidence(ctx context.Context, olderThan time.Duration) (int, error) {
	if olderThan < time.Minute {
		olderThan = time.Minute
	}
	cutoff := s.now().UTC().Add(-olderThan)
	rows, err := s.db.QueryContext(ctx, `
		UPDATE identity.evidence
		SET deleted_at = CURRENT_TIMESTAMP
		WHERE verification_id IS NULL AND deleted_at IS NULL AND created_at < $1
		RETURNING storage_key`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("expire unlinked evidence: %w", err)
	}
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return 0, err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(keys) == 0 {
		return 0, nil
	}
	deleteFiles(s.store, keys)
	return len(keys), nil
}

// SweepOrphanEvidence removes evidence files whose database row disappeared,
// for example when an account deletion cascaded identity.verifications and
// identity.evidence. Only files older than the cutoff are considered, so a file
// being uploaded right now is never deleted.
func (s *Service) SweepOrphanEvidence(ctx context.Context, olderThan time.Duration) (int, error) {
	if olderThan < time.Minute {
		olderThan = time.Minute
	}
	cutoff := s.now().UTC().Add(-olderThan)
	keys, err := s.store.ListOlderThan(cutoff)
	if err != nil {
		return 0, fmt.Errorf("list evidence files: %w", err)
	}
	if len(keys) == 0 {
		return 0, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT storage_key FROM identity.evidence WHERE deleted_at IS NULL`)
	if err != nil {
		return 0, fmt.Errorf("list evidence metadata: %w", err)
	}
	referenced := make(map[string]struct{})
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return 0, err
		}
		referenced[key] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	deleted := 0
	for _, key := range keys {
		if _, ok := referenced[key]; ok {
			continue
		}
		if err := s.store.Delete(key); err != nil {
			log.Printf("delete orphan identity evidence: %v", err)
			continue
		}
		deleted++
	}
	return deleted, nil
}

func (s *Service) CheckEligibility(ctx context.Context, userID string) (Eligibility, error) {
	verification, err := scanVerification(s.db.QueryRowContext(ctx,
		verificationSelect+` WHERE user_id = $1 AND status = 'approved'
		ORDER BY verified_at DESC NULLS LAST, created_at DESC LIMIT 1`, strings.TrimSpace(userID)))
	if errors.Is(err, sql.ErrNoRows) {
		return Eligibility{Status: "not_verified", Reason: "no approved identity verification"}, nil
	}
	if err != nil {
		return Eligibility{}, err
	}
	now := s.now().UTC()
	if !verification.IsAdult {
		return Eligibility{Status: verification.Status, Reason: "the verified ID holder is under 18"}, nil
	}
	if verification.ExpiresAt != nil && !verification.ExpiresAt.After(now) {
		return Eligibility{Status: "expired", Reason: "the identity verification has expired"}, nil
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if verification.IDExpiryDate != nil && verification.IDExpiryDate.Before(today) {
		return Eligibility{Status: "expired", Reason: "the ID has expired"}, nil
	}
	if !verification.NameMatch {
		return Eligibility{Status: verification.Status, Reason: "the ID name does not match the account name"}, nil
	}
	return Eligibility{
		Eligible:         true,
		Status:           verification.Status,
		VerificationID:   verification.ID,
		VerifiedFullName: verification.VerifiedFullName,
		VerifiedAt:       verification.VerifiedAt,
		ExpiresAt:        verification.ExpiresAt,
	}, nil
}

func (s *Service) ListQueue(ctx context.Context, status string, limit, offset int) ([]Verification, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx, verificationSelect+`
		WHERE (($1 = '' AND status IN ('pending', 'processing')) OR status = $1)
		ORDER BY created_at ASC
		LIMIT $2 OFFSET $3`, status, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Verification
	for rows.Next() {
		verification, err := scanVerificationRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, verification)
	}
	return out, rows.Err()
}

func (s *Service) GetDetail(ctx context.Context, id string) (VerificationDetail, error) {
	verification, err := scanVerification(s.db.QueryRowContext(ctx,
		verificationSelect+` WHERE id = $1`, strings.TrimSpace(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return VerificationDetail{}, ErrNotFound
	}
	if err != nil {
		return VerificationDetail{}, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, COALESCE(verification_id, ''), kind, content_type,
		       byte_size, sha256, created_at, deleted_at
		FROM identity.evidence
		WHERE verification_id = $1 AND deleted_at IS NULL
		ORDER BY created_at ASC`, verification.ID)
	if err != nil {
		return VerificationDetail{}, err
	}
	defer rows.Close()
	var evidence []Evidence
	for rows.Next() {
		var item Evidence
		var deletedAt sql.NullTime
		if err := rows.Scan(&item.ID, &item.UserID, &item.VerificationID, &item.Kind,
			&item.ContentType, &item.ByteSize, &item.SHA256, &item.CreatedAt, &deletedAt); err != nil {
			return VerificationDetail{}, err
		}
		item.DeletedAt = nullableTime(deletedAt)
		evidence = append(evidence, item)
	}
	if err := rows.Err(); err != nil {
		return VerificationDetail{}, err
	}
	return VerificationDetail{Verification: verification, Evidence: evidence}, nil
}

func (s *Service) ReadEvidence(ctx context.Context, verificationID, kind string) (string, []byte, error) {
	kind, err := NormalizeEvidenceKind(kind)
	if err != nil {
		return "", nil, err
	}
	var storageKey, contentType string
	err = s.db.QueryRowContext(ctx, `
		SELECT storage_key, content_type
		FROM identity.evidence
		WHERE verification_id = $1 AND kind = $2 AND deleted_at IS NULL
		ORDER BY created_at DESC LIMIT 1`, strings.TrimSpace(verificationID), kind).
		Scan(&storageKey, &contentType)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, err
	}
	content, err := s.store.Read(storageKey)
	if err != nil {
		return "", nil, fmt.Errorf("read evidence: %w", err)
	}
	return contentType, content, nil
}

func (s *Service) Review(ctx context.Context, reviewerID, id string, input ReviewInput) (Verification, error) {
	decision := strings.ToLower(strings.TrimSpace(input.Decision))
	if decision != StatusApproved && decision != StatusRejected {
		return Verification{}, ErrInvalidDecision
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Verification{}, fmt.Errorf("begin review: %w", err)
	}
	defer tx.Rollback()

	verification, err := scanVerification(tx.QueryRowContext(ctx,
		verificationSelect+` WHERE id = $1 FOR UPDATE`, strings.TrimSpace(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return Verification{}, ErrNotFound
	}
	if err != nil {
		return Verification{}, err
	}
	if verification.Status != StatusPending && verification.Status != StatusProcessing {
		return Verification{}, fmt.Errorf("%w: verification is %s", ErrInvalidInput, verification.Status)
	}
	keys, err := evidenceKeys(ctx, tx, verification.ID)
	if err != nil {
		return Verification{}, err
	}

	if decision == StatusRejected {
		reason := strings.TrimSpace(input.RejectionReason)
		if reason == "" {
			reason = "verification rejected"
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE identity.verifications
			SET status = 'rejected', reviewed_by = $2, reviewed_at = CURRENT_TIMESTAMP,
			    rejection_reason = $3, review_note = $4, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1`, verification.ID, strings.TrimSpace(reviewerID), reason, strings.TrimSpace(input.ReviewNote))
		if err != nil {
			return Verification{}, fmt.Errorf("reject verification: %w", err)
		}
		if err := insertEvent(ctx, tx, verification.ID, reviewerID, "rejected", reason); err != nil {
			return Verification{}, err
		}
		if err := markEvidenceDeleted(ctx, tx, verification.ID); err != nil {
			return Verification{}, err
		}
		if err := tx.Commit(); err != nil {
			return Verification{}, fmt.Errorf("commit rejection: %w", err)
		}
		deleteFiles(s.store, keys)
		verification.Status = StatusRejected
		verification.RejectionReason = reason
		return verification, nil
	}

	fullName := strings.TrimSpace(input.FullName)
	if fullName == "" {
		return Verification{}, fmt.Errorf("%w: full_name is required", ErrInvalidInput)
	}
	if !NameMatches(verification.AccountFullName, fullName) {
		return Verification{}, ErrNameMismatch
	}
	documentNumber, err := NormalizeDocumentNumber(verification.DocumentType, input.DocumentNumber)
	if err != nil {
		return Verification{}, err
	}
	dob, err := ParseDate(input.DateOfBirth)
	if err != nil || dob == nil {
		return Verification{}, fmt.Errorf("%w: date_of_birth is required", ErrInvalidInput)
	}
	now := s.now().UTC()
	if !IsAdult(*dob, now) {
		return Verification{}, ErrNotAdult
	}
	expiry, err := ParseDate(input.IDExpiryDate)
	if err != nil {
		return Verification{}, err
	}
	if expiry != nil && expiry.Before(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)) {
		return Verification{}, ErrIDExpired
	}
	documentHash := HashDocumentNumber(s.pepper, documentNumber)
	// Keep the existing approval live until the new review actually passes. If
	// this transaction rolls back, the user does not lose eligibility.
	_, err = tx.ExecContext(ctx, `
		UPDATE identity.verifications
		SET status = 'superseded', updated_at = CURRENT_TIMESTAMP
		WHERE user_id = $1 AND status = 'approved' AND id <> $2`,
		verification.UserID, verification.ID)
	if err != nil {
		return Verification{}, fmt.Errorf("supersede prior approval: %w", err)
	}
	var used bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
		    SELECT 1 FROM identity.verifications
		    WHERE status = 'approved' AND document_number_hash = $1 AND id <> $2
		)`, documentHash, verification.ID).Scan(&used)
	if err != nil {
		return Verification{}, fmt.Errorf("check document uniqueness: %w", err)
	}
	if used {
		return Verification{}, ErrIDAlreadyUsed
	}

	var expiresAt *time.Time
	if expiry != nil {
		end := time.Date(expiry.Year(), expiry.Month(), expiry.Day(), 23, 59, 59, 0, time.UTC)
		expiresAt = &end
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE identity.verifications
		SET status = 'approved', verified_full_name = $2, name_match = TRUE,
		    document_number_hash = $3, document_number_masked = $4,
		    date_of_birth = $5, is_adult = TRUE, id_expiry_date = $6,
		    expires_at = $7, reviewed_by = $8, reviewed_at = CURRENT_TIMESTAMP,
		    verified_at = CURRENT_TIMESTAMP,
		    review_note = $9, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`,
		verification.ID, fullName, documentHash, MaskDocumentNumber(documentNumber),
		*dob, expiry, expiresAt, strings.TrimSpace(reviewerID), strings.TrimSpace(input.ReviewNote))
	if err != nil {
		if isUniqueViolation(err) {
			return Verification{}, ErrIDAlreadyUsed
		}
		return Verification{}, fmt.Errorf("approve verification: %w", err)
	}
	if err := insertEvent(ctx, tx, verification.ID, reviewerID, "approved", input.ReviewNote); err != nil {
		return Verification{}, err
	}
	if err := markEvidenceDeleted(ctx, tx, verification.ID); err != nil {
		return Verification{}, err
	}
	if err := tx.Commit(); err != nil {
		return Verification{}, fmt.Errorf("commit approval: %w", err)
	}
	deleteFiles(s.store, keys)
	verification.Status = StatusApproved
	verification.VerifiedFullName = fullName
	verification.NameMatch = true
	verification.DocumentNumberMasked = MaskDocumentNumber(documentNumber)
	verification.DateOfBirth = dob
	verification.IsAdult = true
	verification.IDExpiryDate = expiry
	verification.ExpiresAt = expiresAt
	verification.ReviewedBy = reviewerID
	verification.VerifiedAt = &now
	return verification, nil
}

const verificationSelect = `
	SELECT id, user_id, status, document_type, document_number_masked,
	       verified_full_name, account_full_name, name_match, date_of_birth,
	       is_adult, id_expiry_date, consent_version, consent_at, provider,
	       provider_reference, COALESCE(reviewed_by, ''), reviewed_at,
	       rejection_reason, review_note, verified_at, expires_at,
	       created_at, updated_at
	FROM identity.verifications`

type scanner interface {
	Scan(dest ...any) error
}

func scanVerification(row scanner) (Verification, error) {
	var verification Verification
	var dob, expiry sql.NullTime
	var reviewedAt, verifiedAt, expiresAt sql.NullTime
	err := row.Scan(
		&verification.ID, &verification.UserID, &verification.Status,
		&verification.DocumentType, &verification.DocumentNumberMasked,
		&verification.VerifiedFullName, &verification.AccountFullName,
		&verification.NameMatch, &dob, &verification.IsAdult, &expiry,
		&verification.ConsentVersion, &verification.ConsentAt,
		&verification.Provider, &verification.ProviderReference,
		&verification.ReviewedBy, &reviewedAt, &verification.RejectionReason,
		&verification.ReviewNote, &verifiedAt, &expiresAt,
		&verification.CreatedAt, &verification.UpdatedAt,
	)
	if err != nil {
		return Verification{}, err
	}
	verification.DateOfBirth = nullableTime(dob)
	verification.IDExpiryDate = nullableTime(expiry)
	verification.ReviewedAt = nullableTime(reviewedAt)
	verification.VerifiedAt = nullableTime(verifiedAt)
	verification.ExpiresAt = nullableTime(expiresAt)
	return verification, nil
}

func scanVerificationRows(rows *sql.Rows) (Verification, error) {
	return scanVerification(rows)
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}

func insertEvent(ctx context.Context, tx *sql.Tx, verificationID, actorID, action, note string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO identity.verification_events (verification_id, actor_id, action, note)
		VALUES ($1, $2, $3, $4)`, verificationID, strings.TrimSpace(actorID), action, note)
	if err != nil {
		return fmt.Errorf("write verification event: %w", err)
	}
	return nil
}

func evidenceKeys(ctx context.Context, tx *sql.Tx, verificationID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT storage_key FROM identity.evidence
		WHERE verification_id = $1 AND deleted_at IS NULL`, verificationID)
	if err != nil {
		return nil, fmt.Errorf("load evidence keys: %w", err)
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func markEvidenceDeleted(ctx context.Context, tx *sql.Tx, verificationID string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE identity.evidence SET deleted_at = CURRENT_TIMESTAMP
		WHERE verification_id = $1 AND deleted_at IS NULL`, verificationID)
	if err != nil {
		return fmt.Errorf("mark evidence deleted: %w", err)
	}
	return nil
}

func deleteFiles(store storage.Store, keys []string) {
	for _, key := range keys {
		if err := store.Delete(key); err != nil {
			log.Printf("delete identity evidence: %v", err)
		}
	}
}

func keysOf(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func allowedEvidenceType(contentType string) bool {
	switch contentType {
	case "image/jpeg", "image/jpg", "image/png", "image/webp":
		return true
	default:
		return false
	}
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505"
}
