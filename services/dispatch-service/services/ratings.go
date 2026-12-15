package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Rating errors. The service layer translates these to gRPC status codes
// (grpcserver) and HTTP statuses (handlers).
var (
	// ErrRatingInvalid is a malformed rating: a score outside 1-5, an unknown
	// kind, or a missing target.
	ErrRatingInvalid = errors.New("invalid rating")
	// ErrRatingNotFound is returned when the job does not exist or the caller
	// was not a party to it, so the endpoint cannot be used to probe ids.
	ErrRatingNotFound = errors.New("rating target not found")
	// ErrRatingState is returned when the job is real and the caller was there,
	// but the job is not finished yet (or has no counterparty to rate).
	ErrRatingState = errors.New("this job cannot be rated")
)

// Rating constants. `service` names the job family, `subject_role` the rated
// party's role in it, and `kind` the sentiment the author chose (or that the
// score implies when they did not choose one).
const (
	RatingServiceRide     = "ride"
	RatingServiceDelivery = "delivery"

	RatingSubjectDriver   = "driver"
	RatingSubjectCustomer = "customer"

	RatingKindComplaint  = "complaint"
	RatingKindNeutral    = "neutral"
	RatingKindCompliment = "compliment"
)

// Rating is one review of a finished ride or delivery. The author rated the
// subject; the subject's role in the job is `subject_role`.
type Rating struct {
	ID string
	// ride | delivery
	Service string
	// taxi_trips.id for a ride, deliveries.id for a delivery.
	ReferenceID string
	// The vendor sub-order behind a delivery rating; empty for rides.
	OrderID      string
	AuthorUserID string
	// The rated user, and their role in the job (driver | customer).
	SubjectUserID string
	SubjectRole   string
	Score         int
	// complaint | neutral | compliment
	Kind    string
	Comment string
	// CreatedAt is when the first rating was written; UpdatedAt changes when the
	// author revises it. A rating is upserted, not appended.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewRating is the author-supplied part of a rating. Kind may be empty, in which
// case it is derived from the score.
type NewRating struct {
	Score   int
	Kind    string
	Comment string
}

// RatingSummary is a person's reputation as a subject: how many ratings they
// received, the average score, and how those split by sentiment.
type RatingSummary struct {
	SubjectUserID string
	SubjectRole   string
	Count         int
	AverageScore  float64
	Complaints    int
	Compliments   int
	Neutrals      int
}

// RatingService owns `service_ratings`. It does not touch the ride or delivery
// state machines: it reads them to decide who may rate a job, then records the
// rating in its own table (and refreshes the driver's denormalized average).
type RatingService struct {
	db *sql.DB
}

func NewRatingService(db *sql.DB) *RatingService {
	return &RatingService{db: db}
}

const ratingSelect = `
	SELECT id, service, reference_id, order_id, author_user_id, subject_user_id,
	       subject_role, score, kind, comment, created_at, updated_at
	FROM service_ratings`

func scanRating(row rowScanner) (Rating, error) {
	var rating Rating
	if err := row.Scan(
		&rating.ID, &rating.Service, &rating.ReferenceID, &rating.OrderID,
		&rating.AuthorUserID, &rating.SubjectUserID, &rating.SubjectRole,
		&rating.Score, &rating.Kind, &rating.Comment,
		&rating.CreatedAt, &rating.UpdatedAt,
	); err != nil {
		return Rating{}, err
	}
	return rating, nil
}

// tripRatingContext is the party information a ride rating needs.
type tripRatingContext struct {
	RiderID      string
	DriverUserID string
	Status       string
}

// loadTripRatingContext reads a trip's parties and status. With lock it takes a
// row lock, so rating cannot race the completion transition.
func loadTripRatingContext(ctx context.Context, tx *sql.Tx, tripID string, lock bool) (tripRatingContext, error) {
	query := `SELECT user_id, status FROM taxi_trips WHERE id = $1`
	if lock {
		query += ` FOR UPDATE`
	}
	var trip tripRatingContext
	if err := tx.QueryRowContext(ctx, query, tripID).Scan(&trip.RiderID, &trip.Status); err != nil {
		if err == sql.ErrNoRows {
			return tripRatingContext{}, ErrRatingNotFound
		}
		return tripRatingContext{}, fmt.Errorf("load trip for rating: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(d.user_id, t.driver_id, '')
		FROM taxi_trips t
		LEFT JOIN drivers d ON d.id = t.driver_id OR d.user_id = t.driver_id
		WHERE t.id = $1`, tripID).Scan(&trip.DriverUserID); err != nil {
		return tripRatingContext{}, fmt.Errorf("load trip driver for rating: %w", err)
	}
	return trip, nil
}

// deliveryRatingContext is the party information a delivery rating needs.
type deliveryRatingContext struct {
	CustomerID   string
	DriverUserID string
	Status       string
	OrderID      string
	MerchantID   string
}

// loadDeliveryRatingContext reads a delivery's parties and status. With lock it
// takes a row lock, so rating cannot race the dropoff/confirmation transitions.
func loadDeliveryRatingContext(ctx context.Context, tx *sql.Tx, deliveryID string, lock bool) (deliveryRatingContext, error) {
	query := `SELECT customer_id, status, COALESCE(order_id, ''), COALESCE(merchant_id, '') FROM deliveries WHERE id = $1`
	if lock {
		query += ` FOR UPDATE`
	}
	var delivery deliveryRatingContext
	if err := tx.QueryRowContext(ctx, query, deliveryID).Scan(
		&delivery.CustomerID, &delivery.Status, &delivery.OrderID, &delivery.MerchantID,
	); err != nil {
		if err == sql.ErrNoRows {
			return deliveryRatingContext{}, ErrRatingNotFound
		}
		return deliveryRatingContext{}, fmt.Errorf("load delivery for rating: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(d.user_id, dl.driver_id, '')
		FROM deliveries dl
		LEFT JOIN drivers d ON d.id = dl.driver_id
		WHERE dl.id = $1`, deliveryID).Scan(&delivery.DriverUserID); err != nil {
		return deliveryRatingContext{}, fmt.Errorf("load delivery driver for rating: %w", err)
	}
	return delivery, nil
}

// RateTrip records the caller's rating of the other party on a completed ride.
// A rider rates the driver; a driver rates the rider. Re-rating replaces the
// caller's previous score. It returns the stored rating and the subject's
// refreshed summary.
func (s *RatingService) RateTrip(ctx context.Context, authorUserID, tripID string, input NewRating) (Rating, RatingSummary, error) {
	authorUserID = strings.TrimSpace(authorUserID)
	tripID = strings.TrimSpace(tripID)
	if authorUserID == "" || tripID == "" {
		return Rating{}, RatingSummary{}, ErrRatingInvalid
	}
	normalized, err := normalizeRating(input)
	if err != nil {
		return Rating{}, RatingSummary{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Rating{}, RatingSummary{}, fmt.Errorf("begin ride rating: %w", err)
	}
	defer tx.Rollback()
	if err := setRideContext(ctx, tx, authorUserID, "user"); err != nil {
		return Rating{}, RatingSummary{}, err
	}

	trip, err := loadTripRatingContext(ctx, tx, tripID, true)
	if err != nil {
		return Rating{}, RatingSummary{}, err
	}
	if trip.Status != RideStatusCompleted {
		return Rating{}, RatingSummary{}, fmt.Errorf("%w: the ride is not completed yet", ErrRatingState)
	}

	var subjectUserID, subjectRole string
	switch authorUserID {
	case trip.RiderID:
		if trip.DriverUserID == "" {
			return Rating{}, RatingSummary{}, fmt.Errorf("%w: the ride has no driver to rate", ErrRatingState)
		}
		subjectUserID, subjectRole = trip.DriverUserID, RatingSubjectDriver
	case trip.DriverUserID:
		if trip.DriverUserID == "" {
			return Rating{}, RatingSummary{}, ErrRatingNotFound
		}
		subjectUserID, subjectRole = trip.RiderID, RatingSubjectCustomer
	default:
		return Rating{}, RatingSummary{}, ErrRatingNotFound
	}

	rating, err := recordRating(ctx, tx, Rating{
		Service:       RatingServiceRide,
		ReferenceID:   tripID,
		AuthorUserID:  authorUserID,
		SubjectUserID: subjectUserID,
		SubjectRole:   subjectRole,
		Score:         normalized.Score,
		Kind:          normalized.Kind,
		Comment:       normalized.Comment,
	})
	if err != nil {
		return Rating{}, RatingSummary{}, err
	}
	summary, err := ratingSummaryTx(ctx, tx, subjectUserID, subjectRole)
	if err != nil {
		return Rating{}, RatingSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return Rating{}, RatingSummary{}, fmt.Errorf("commit ride rating: %w", err)
	}
	return rating, summary, nil
}

// RateDelivery records the caller's rating of the other party on a delivered
// order. The customer rates the courier; the courier rates the customer.
// Delivered (soft-completed) is enough: the customer may rate while still
// deciding whether to confirm.
func (s *RatingService) RateDelivery(ctx context.Context, authorUserID, deliveryID string, input NewRating) (Rating, RatingSummary, error) {
	authorUserID = strings.TrimSpace(authorUserID)
	deliveryID = strings.TrimSpace(deliveryID)
	if authorUserID == "" || deliveryID == "" {
		return Rating{}, RatingSummary{}, ErrRatingInvalid
	}
	normalized, err := normalizeRating(input)
	if err != nil {
		return Rating{}, RatingSummary{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Rating{}, RatingSummary{}, fmt.Errorf("begin delivery rating: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, authorUserID, "user"); err != nil {
		return Rating{}, RatingSummary{}, err
	}

	delivery, err := loadDeliveryRatingContext(ctx, tx, deliveryID, true)
	if err != nil {
		return Rating{}, RatingSummary{}, err
	}
	if delivery.Status != DeliveryStatusDelivered && delivery.Status != DeliveryStatusCompleted {
		return Rating{}, RatingSummary{}, fmt.Errorf("%w: the delivery is not delivered yet", ErrRatingState)
	}

	var subjectUserID, subjectRole string
	switch authorUserID {
	case delivery.CustomerID:
		if delivery.DriverUserID == "" {
			return Rating{}, RatingSummary{}, fmt.Errorf("%w: the delivery has no courier to rate", ErrRatingState)
		}
		subjectUserID, subjectRole = delivery.DriverUserID, RatingSubjectDriver
	case delivery.DriverUserID:
		if delivery.DriverUserID == "" {
			return Rating{}, RatingSummary{}, ErrRatingNotFound
		}
		subjectUserID, subjectRole = delivery.CustomerID, RatingSubjectCustomer
	default:
		return Rating{}, RatingSummary{}, ErrRatingNotFound
	}

	rating, err := recordRating(ctx, tx, Rating{
		Service:       RatingServiceDelivery,
		ReferenceID:   deliveryID,
		OrderID:       delivery.OrderID,
		AuthorUserID:  authorUserID,
		SubjectUserID: subjectUserID,
		SubjectRole:   subjectRole,
		Score:         normalized.Score,
		Kind:          normalized.Kind,
		Comment:       normalized.Comment,
	})
	if err != nil {
		return Rating{}, RatingSummary{}, err
	}
	summary, err := ratingSummaryTx(ctx, tx, subjectUserID, subjectRole)
	if err != nil {
		return Rating{}, RatingSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return Rating{}, RatingSummary{}, fmt.Errorf("commit delivery rating: %w", err)
	}
	return rating, summary, nil
}

// ListTripRatings returns every rating left on a ride. The caller must be the
// rider or the driver; anyone else gets ErrRatingNotFound.
func (s *RatingService) ListTripRatings(ctx context.Context, callerID, tripID string) ([]Rating, error) {
	callerID = strings.TrimSpace(callerID)
	tripID = strings.TrimSpace(tripID)
	if callerID == "" || tripID == "" {
		return nil, ErrRatingInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin ride ratings read: %w", err)
	}
	defer tx.Rollback()
	if err := setRideContext(ctx, tx, callerID, "user"); err != nil {
		return nil, err
	}
	trip, err := loadTripRatingContext(ctx, tx, tripID, false)
	if err != nil {
		return nil, err
	}
	if callerID != trip.RiderID && callerID != trip.DriverUserID {
		return nil, ErrRatingNotFound
	}
	ratings, err := listRatingsTx(ctx, tx, RatingServiceRide, tripID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit ride ratings read: %w", err)
	}
	return ratings, nil
}

// ListDeliveryRatings returns every rating left on a delivery. The customer, the
// courier, and a merchant member who manages the sub-order may read them, so the
// merchant dashboard can surface courier complaints.
func (s *RatingService) ListDeliveryRatings(ctx context.Context, callerID, deliveryID string) ([]Rating, error) {
	callerID = strings.TrimSpace(callerID)
	deliveryID = strings.TrimSpace(deliveryID)
	if callerID == "" || deliveryID == "" {
		return nil, ErrRatingInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin delivery ratings read: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, callerID, "user"); err != nil {
		return nil, err
	}
	delivery, err := loadDeliveryRatingContext(ctx, tx, deliveryID, false)
	if err != nil {
		return nil, err
	}
	allowed := callerID == delivery.CustomerID || callerID == delivery.DriverUserID
	if !allowed {
		allowed, err = merchantCanManageTx(ctx, tx, delivery.MerchantID, callerID)
		if err != nil {
			return nil, err
		}
	}
	if !allowed {
		return nil, ErrRatingNotFound
	}
	ratings, err := listRatingsTx(ctx, tx, RatingServiceDelivery, deliveryID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit delivery ratings read: %w", err)
	}
	return ratings, nil
}

// RatingSummary returns a person's reputation in a role. It reads across both
// services, because a courier is a driver whether the job was a ride or a
// delivery. Any authenticated caller may read a summary; it is the public
// reputation shown when a courier is offered a job.
func (s *RatingService) RatingSummary(ctx context.Context, subjectUserID, subjectRole string) (RatingSummary, error) {
	subjectUserID = strings.TrimSpace(subjectUserID)
	subjectRole = strings.TrimSpace(subjectRole)
	if subjectUserID == "" || !validSubjectRole(subjectRole) {
		return RatingSummary{}, fmt.Errorf("%w: a subject user and a driver/customer role are required", ErrRatingInvalid)
	}
	var summary RatingSummary
	summary.SubjectUserID = subjectUserID
	summary.SubjectRole = subjectRole
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(AVG(score), 0)::float8,
		       COUNT(*) FILTER (WHERE kind = 'complaint'),
		       COUNT(*) FILTER (WHERE kind = 'compliment'),
		       COUNT(*) FILTER (WHERE kind = 'neutral')
		FROM service_ratings
		WHERE subject_user_id = $1 AND subject_role = $2`,
		subjectUserID, subjectRole,
	).Scan(&summary.Count, &summary.AverageScore, &summary.Complaints, &summary.Compliments, &summary.Neutrals); err != nil {
		return RatingSummary{}, fmt.Errorf("read rating summary: %w", err)
	}
	summary.AverageScore = math.Round(summary.AverageScore*100) / 100
	return summary, nil
}

// recordRating upserts the author's rating for a job and refreshes the driver's
// denormalized average when the subject is a driver. The unique index on
// (service, reference_id, author_user_id) is what makes it one-per-author.
func recordRating(ctx context.Context, tx *sql.Tx, rating Rating) (Rating, error) {
	row := tx.QueryRowContext(ctx, `
		INSERT INTO service_ratings
		    (service, reference_id, order_id, author_user_id, subject_user_id,
		     subject_role, score, kind, comment)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (service, reference_id, author_user_id)
		DO UPDATE SET
		    order_id = EXCLUDED.order_id,
		    subject_user_id = EXCLUDED.subject_user_id,
		    subject_role = EXCLUDED.subject_role,
		    score = EXCLUDED.score,
		    kind = EXCLUDED.kind,
		    comment = EXCLUDED.comment,
		    updated_at = CURRENT_TIMESTAMP
		RETURNING id, service, reference_id, order_id, author_user_id,
		          subject_user_id, subject_role, score, kind, comment,
		          created_at, updated_at`,
		rating.Service, rating.ReferenceID, rating.OrderID, rating.AuthorUserID,
		rating.SubjectUserID, rating.SubjectRole, rating.Score, rating.Kind, rating.Comment)
	stored, err := scanRating(row)
	if err != nil {
		return Rating{}, fmt.Errorf("record rating: %w", err)
	}

	// Keep the monolith's `drivers.rating` in step with the ratings table so the
	// existing rider-facing match UI shows the real average. It is a denormalized
	// cache: service_ratings stays the source of truth.
	if stored.SubjectRole == RatingSubjectDriver {
		if _, err := tx.ExecContext(ctx, `
			UPDATE drivers
			SET rating = (
			    SELECT COALESCE(ROUND(AVG(score)::numeric, 1), 0.0)
			    FROM service_ratings
			    WHERE subject_role = 'driver' AND subject_user_id = drivers.user_id
			)
			WHERE user_id = $1`, stored.SubjectUserID); err != nil {
			return Rating{}, fmt.Errorf("refresh driver rating: %w", err)
		}
	}
	return stored, nil
}

func listRatingsTx(ctx context.Context, tx *sql.Tx, service, referenceID string) ([]Rating, error) {
	rows, err := tx.QueryContext(ctx, ratingSelect+`
		WHERE service = $1 AND reference_id = $2
		ORDER BY created_at ASC, id ASC`, service, referenceID)
	if err != nil {
		return nil, fmt.Errorf("query ratings: %w", err)
	}
	defer rows.Close()

	ratings := make([]Rating, 0)
	for rows.Next() {
		rating, err := scanRating(rows)
		if err != nil {
			return nil, err
		}
		ratings = append(ratings, rating)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ratings, nil
}

func ratingSummaryTx(ctx context.Context, tx *sql.Tx, subjectUserID, subjectRole string) (RatingSummary, error) {
	var summary RatingSummary
	summary.SubjectUserID = subjectUserID
	summary.SubjectRole = subjectRole
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(AVG(score), 0)::float8,
		       COUNT(*) FILTER (WHERE kind = 'complaint'),
		       COUNT(*) FILTER (WHERE kind = 'compliment'),
		       COUNT(*) FILTER (WHERE kind = 'neutral')
		FROM service_ratings
		WHERE subject_user_id = $1 AND subject_role = $2`,
		subjectUserID, subjectRole,
	).Scan(&summary.Count, &summary.AverageScore, &summary.Complaints, &summary.Compliments, &summary.Neutrals); err != nil {
		return RatingSummary{}, fmt.Errorf("read rating summary: %w", err)
	}
	summary.AverageScore = math.Round(summary.AverageScore*100) / 100
	return summary, nil
}

func validSubjectRole(role string) bool {
	return role == RatingSubjectDriver || role == RatingSubjectCustomer
}

// normalizeRating validates the author's input and fills in a kind when they did
// not pick one. A comment is truncated, not rejected, so a long note never fails
// the whole rating.
func normalizeRating(input NewRating) (NewRating, error) {
	if input.Score < 1 || input.Score > 5 {
		return NewRating{}, fmt.Errorf("%w: score must be between 1 and 5", ErrRatingInvalid)
	}
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	if kind == "" {
		kind = deriveRatingKind(input.Score)
	}
	switch kind {
	case RatingKindComplaint, RatingKindNeutral, RatingKindCompliment:
	default:
		return NewRating{}, fmt.Errorf("%w: kind must be complaint, neutral or compliment", ErrRatingInvalid)
	}
	comment := strings.TrimSpace(input.Comment)
	if runes := []rune(comment); len(runes) > 1000 {
		comment = string(runes[:1000])
	}
	return NewRating{Score: input.Score, Kind: kind, Comment: comment}, nil
}

// deriveRatingKind turns a bare score into a sentiment: 1-2 is a complaint, 4-5
// a compliment, 3 neutral.
func deriveRatingKind(score int) string {
	switch {
	case score <= 2:
		return RatingKindComplaint
	case score >= 4:
		return RatingKindCompliment
	default:
		return RatingKindNeutral
	}
}
