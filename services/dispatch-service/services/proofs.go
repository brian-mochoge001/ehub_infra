package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// ErrProofRequired is returned when a step needs a courier photo that the
// request did not carry, or a merchant action needs a pending photo that does
// not exist. It is a bad request, not a conflict: the action is well-formed, the
// evidence is missing.
var ErrProofRequired = errors.New("a photo is required for this step")

// Proof kinds and statuses. A pickup proof is acted on by a merchant member; a
// dropoff proof is the courier's evidence of delivery. A recipient-ID proof is
// liquor-only evidence that the courier checked the national ID at the door.
const (
	ProofKindPickup      = "pickup"
	ProofKindDropoff     = "dropoff"
	ProofKindRecipientID = "recipient_id"

	ProofStatusPending  = "pending"
	ProofStatusVerified = "verified"
	ProofStatusRejected = "rejected"
)

// DeliveryProof is one photo a courier attached to a delivery step. Only the
// reference is stored: the client uploads the image to object storage and sends
// the URL, so the service never handles bytes.
type DeliveryProof struct {
	ID         string
	DeliveryID string
	// pickup | dropoff | recipient_id
	Kind     string
	PhotoURL string
	// TakenBy is the courier's user id.
	TakenBy string
	TakenAt time.Time
	Status  string
	// VerifiedBy is the merchant member who acted on a pickup proof; empty for
	// a dropoff proof, which no merchant verifies.
	VerifiedBy      string
	VerifiedAt      *time.Time
	RejectionReason string
	Notes           string
}

// attachProofs fills PickupProof/DropoffProof/RecipientIDProof on each delivery
// with the latest proof of that kind. The rows are read in the caller's
// transaction so the proofs and the delivery state are consistent.
func attachProofs(ctx context.Context, tx *sql.Tx, deliveries []Delivery) ([]Delivery, error) {
	if len(deliveries) == 0 {
		return deliveries, nil
	}
	ids := make([]string, 0, len(deliveries))
	for _, delivery := range deliveries {
		ids = append(ids, delivery.ID)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT ON (delivery_id, kind)
		       id, delivery_id, kind, photo_url, taken_by, taken_at, status,
		       COALESCE(verified_by, ''), verified_at, rejection_reason, notes
		FROM delivery_proofs
		WHERE delivery_id = ANY($1)
		ORDER BY delivery_id, kind, created_at DESC, id DESC`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("query delivery proofs: %w", err)
	}
	defer rows.Close()

	byDelivery := make(map[string]*Delivery, len(deliveries))
	for i := range deliveries {
		byDelivery[deliveries[i].ID] = &deliveries[i]
	}

	for rows.Next() {
		var proof DeliveryProof
		var verifiedAt sql.NullTime
		if err := rows.Scan(
			&proof.ID, &proof.DeliveryID, &proof.Kind, &proof.PhotoURL,
			&proof.TakenBy, &proof.TakenAt, &proof.Status,
			&proof.VerifiedBy, &verifiedAt, &proof.RejectionReason, &proof.Notes,
		); err != nil {
			return nil, err
		}
		proof.VerifiedAt = nullableTime(verifiedAt)
		delivery, ok := byDelivery[proof.DeliveryID]
		if !ok {
			continue
		}
		switch proof.Kind {
		case ProofKindPickup:
			delivery.PickupProof = &proof
		case ProofKindDropoff:
			delivery.DropoffProof = &proof
		case ProofKindRecipientID:
			delivery.RecipientIDProof = &proof
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return deliveries, nil
}

// merchantCanManageTx reports whether userID may act on behalf of the merchant:
// the owner, or an active manager/cashier on its staff. This is the authorization
// for the readiness stamp, the cashier release and a proof rejection. A caller
// who is neither gets the same NotFound as a stranger, so the endpoints cannot
// be used to probe delivery or merchant ids.
//
// `business_staff` is the monolith's table; dispatch reads it (see
// infra/db/OWNERSHIP.md). The merchant-service will supersede it, and this
// predicate is the one place to move when it does.
func merchantCanManageTx(ctx context.Context, tx *sql.Tx, merchantID, userID string) (bool, error) {
	if merchantID == "" || userID == "" {
		return false, nil
	}
	var allowed bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM businesses WHERE id = $1 AND owner_id = $2)
		    OR EXISTS (
		        SELECT 1 FROM business_staff
		        WHERE business_id = $1
		          AND user_id = $2
		          AND is_active
		          AND role IN ('manager', 'cashier')
		    )`, merchantID, userID).Scan(&allowed); err != nil {
		return false, fmt.Errorf("check merchant membership: %w", err)
	}
	return allowed, nil
}
