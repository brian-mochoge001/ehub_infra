package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
)

const bookingColumns = `
	b.id::text,
	b.user_id,
	b.showtime_id::text,
	m.title,
	c.name,
	t.hall_name,
	t.starts_at,
	b.total_kes::float8,
	b.currency,
	b.status,
	b.payment_status,
	b.payment_transaction_id,
	b.paid_at,
	b.expires_at,
	b.guest_note,
	b.created_at,
	b.updated_at`

func scanBooking(row rowScanner) (Booking, error) {
	var booking Booking
	var paidAt sql.NullTime
	err := row.Scan(
		&booking.ID, &booking.UserID, &booking.ShowtimeID, &booking.MovieTitle,
		&booking.CinemaName, &booking.HallName, &booking.StartsAt,
		&booking.TotalKES, &booking.Currency, &booking.Status,
		&booking.PaymentStatus, &booking.PaymentTransactionID,
		&paidAt, &booking.ExpiresAt, &booking.GuestNote,
		&booking.CreatedAt, &booking.UpdatedAt,
	)
	if paidAt.Valid {
		booking.PaidAt = &paidAt.Time
	}
	return booking, err
}

func (s *Service) bookingSeats(ctx context.Context, bookingID string) ([]BookingSeat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT seat_code, price_kes::float8
		  FROM cinema.booking_seats
		 WHERE booking_id::text = $1
		 ORDER BY seat_code`, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seats := make([]BookingSeat, 0)
	for rows.Next() {
		var seat BookingSeat
		if err := rows.Scan(&seat.Code, &seat.PriceKES); err != nil {
			return nil, err
		}
		seats = append(seats, seat)
	}
	return seats, rows.Err()
}

func (s *Service) GetBooking(ctx context.Context, userID, bookingID string) (Booking, error) {
	userID = strings.TrimSpace(userID)
	bookingID = strings.TrimSpace(bookingID)
	if userID == "" {
		return Booking{}, invalid("authenticated user is required")
	}
	if bookingID == "" {
		return Booking{}, invalid("booking_id is required")
	}
	booking, err := scanBooking(s.db.QueryRowContext(ctx, `
		SELECT `+bookingColumns+`
		  FROM cinema.bookings b
		  JOIN cinema.showtimes t ON t.id = b.showtime_id
		  JOIN cinema.movies m ON m.id = t.movie_id
		  JOIN cinema.cinemas c ON c.id = t.cinema_id
		 WHERE b.id::text = $1 AND b.user_id = $2`, bookingID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	booking.Seats, err = s.bookingSeats(ctx, booking.ID)
	if err != nil {
		return Booking{}, err
	}
	return booking, nil
}

func (s *Service) ListMyBookings(ctx context.Context, userID, status string, limit, offset int) ([]Booking, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, invalid("authenticated user is required")
	}
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && !validBookingStatus(status) {
		return nil, invalid("unknown booking status")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+bookingColumns+`
		  FROM cinema.bookings b
		  JOIN cinema.showtimes t ON t.id = b.showtime_id
		  JOIN cinema.movies m ON m.id = t.movie_id
		  JOIN cinema.cinemas c ON c.id = t.cinema_id
		 WHERE b.user_id = $1
		   AND ($2 = '' OR b.status = $2)
		 ORDER BY b.created_at DESC
		 LIMIT $3 OFFSET $4`,
		userID, status, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bookings := make([]Booking, 0)
	for rows.Next() {
		booking, err := scanBooking(rows)
		if err != nil {
			return nil, err
		}
		bookings = append(bookings, booking)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range bookings {
		bookings[i].Seats, err = s.bookingSeats(ctx, bookings[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return bookings, nil
}

// CreateBooking creates an unpaid seat hold. The showtime row is locked for the
// duration of the transaction, which serializes seat claims even before the
// partial unique index is reached. A second request for a held seat returns a
// conflict, never a duplicate booking.
func (s *Service) CreateBooking(ctx context.Context, userID, showtimeID string, rawSeats []string, guestNote string) (Booking, error) {
	userID = strings.TrimSpace(userID)
	showtimeID = strings.TrimSpace(showtimeID)
	guestNote = strings.TrimSpace(guestNote)
	if userID == "" {
		return Booking{}, invalid("authenticated user is required")
	}
	if showtimeID == "" {
		return Booking{}, invalid("showtime_id is required")
	}
	if len(guestNote) > 1000 {
		return Booking{}, invalid("guest_note must be at most 1000 characters")
	}
	seatCodes, err := NormalizeSeatCodes(rawSeats)
	if err != nil {
		return Booking{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback()

	var (
		priceKES      float64
		rowSeatCounts pq.Int64Array
		status        string
		startsAt      time.Time
	)
	err = tx.QueryRowContext(ctx, `
		SELECT price_kes::float8, row_seat_counts, status, starts_at
		  FROM cinema.showtimes
		 WHERE id::text = $1
		 FOR UPDATE`, showtimeID).
		Scan(&priceKES, &rowSeatCounts, &status, &startsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if status != ShowtimeStatusScheduled {
		return Booking{}, fmt.Errorf("%w: this showtime is not on sale", ErrConflict)
	}
	if !startsAt.After(s.now()) {
		return Booking{}, fmt.Errorf("%w: this showtime has already started", ErrConflict)
	}
	layout := make([]int, len(rowSeatCounts))
	for i, count := range rowSeatCounts {
		layout[i] = int(count)
	}
	if err := validateLayout(seatCodes, layout); err != nil {
		return Booking{}, err
	}
	if err := expireShowtimeHolds(ctx, tx, showtimeID); err != nil {
		return Booking{}, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT bs.seat_code
		  FROM cinema.booking_seats bs
		  JOIN cinema.bookings b ON b.id = bs.booking_id
		 WHERE bs.showtime_id = $1::uuid
		   AND bs.released_at IS NULL
		   AND (b.status = 'confirmed'
		        OR (b.status = 'pending' AND b.expires_at > CURRENT_TIMESTAMP))`,
		showtimeID)
	if err != nil {
		return Booking{}, err
	}
	occupied := make(map[string]bool, len(seatCodes))
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			rows.Close()
			return Booking{}, err
		}
		occupied[code] = true
	}
	if err := rows.Close(); err != nil {
		return Booking{}, err
	}
	if err := rows.Err(); err != nil {
		return Booking{}, err
	}
	for _, code := range seatCodes {
		if occupied[code] {
			return Booking{}, fmt.Errorf("%w: seat %s is no longer available", ErrConflict, code)
		}
	}

	total := roundMoney(priceKES * float64(len(seatCodes)))
	expiresAt := s.now().Add(s.holdFor)
	var bookingID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cinema.bookings (
			user_id, showtime_id, status, total_kes, currency, guest_note, expires_at
		) VALUES ($1,$2::uuid,'pending',$3,'KES',$4,$5)
		RETURNING id::text`,
		userID, showtimeID, total, guestNote, expiresAt).Scan(&bookingID)
	if err != nil {
		return Booking{}, mapDBError(err)
	}
	for _, code := range seatCodes {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cinema.booking_seats (booking_id, showtime_id, seat_code, price_kes)
			VALUES ($1::uuid,$2::uuid,$3,$4)`,
			bookingID, showtimeID, code, roundMoney(priceKES)); err != nil {
			return Booking{}, mapDBError(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Booking{}, mapDBError(err)
	}
	return s.GetBooking(ctx, userID, bookingID)
}

func (s *Service) PayBooking(ctx context.Context, userID, bookingID string) (Booking, error) {
	userID = strings.TrimSpace(userID)
	bookingID = strings.TrimSpace(bookingID)
	if userID == "" || bookingID == "" {
		return Booking{}, invalid("authenticated user and booking_id are required")
	}
	if s.wallet == nil {
		return Booking{}, ErrPaymentUnavailable
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback()

	var status, paymentStatus, currency string
	var total float64
	var expiresAt, startsAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT b.status, b.payment_status, b.total_kes::float8, b.currency,
		       b.expires_at, t.starts_at
		  FROM cinema.bookings b
		  JOIN cinema.showtimes t ON t.id = b.showtime_id
		 WHERE b.id::text = $1 AND b.user_id = $2
		 FOR UPDATE OF b`, bookingID, userID).
		Scan(&status, &paymentStatus, &total, &currency, &expiresAt, &startsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if paymentStatus == PaymentStatusPaid {
		if err := tx.Rollback(); err != nil {
			return Booking{}, err
		}
		return s.GetBooking(ctx, userID, bookingID)
	}
	if status == BookingStatusExpired {
		return Booking{}, fmt.Errorf("%w: this seat hold has expired", ErrConflict)
	}
	if status != BookingStatusPending {
		return Booking{}, fmt.Errorf("%w: only an unpaid seat hold can be paid", ErrConflict)
	}
	if !expiresAt.After(s.now()) || !startsAt.After(s.now()) {
		if _, err := tx.ExecContext(ctx, `
			UPDATE cinema.booking_seats
			   SET released_at = CURRENT_TIMESTAMP
			 WHERE booking_id::text = $1 AND released_at IS NULL`, bookingID); err != nil {
			return Booking{}, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE cinema.bookings
			   SET status = 'expired', updated_at = CURRENT_TIMESTAMP
			 WHERE id::text = $1`, bookingID); err != nil {
			return Booking{}, err
		}
		if err := tx.Commit(); err != nil {
			return Booking{}, err
		}
		return Booking{}, fmt.Errorf("%w: this seat hold has expired", ErrConflict)
	}
	if total <= 0 {
		return Booking{}, fmt.Errorf("%w: booking total must be positive", ErrConflict)
	}

	transactionID, err := s.wallet.Debit(
		ctx, userID, total, currency, "cinema", bookingID, "cinema-booking:"+bookingID)
	if err != nil {
		return Booking{}, err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE cinema.bookings
		   SET status = 'confirmed', payment_status = 'paid',
		       payment_transaction_id = $3, paid_at = CURRENT_TIMESTAMP,
		       updated_at = CURRENT_TIMESTAMP
		 WHERE id::text = $1 AND user_id = $2
		   AND status = 'pending' AND payment_status = 'unpaid'`,
		bookingID, userID, transactionID)
	if err != nil {
		return Booking{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		if err != nil {
			return Booking{}, err
		}
		return Booking{}, ErrConflict
	}
	if err := tx.Commit(); err != nil {
		return Booking{}, err
	}
	return s.GetBooking(ctx, userID, bookingID)
}

func (s *Service) CancelBooking(ctx context.Context, userID, bookingID, reason string) (Booking, error) {
	userID = strings.TrimSpace(userID)
	bookingID = strings.TrimSpace(bookingID)
	reason = strings.TrimSpace(reason)
	if userID == "" {
		return Booking{}, invalid("authenticated user is required")
	}
	if bookingID == "" {
		return Booking{}, invalid("booking_id is required")
	}
	if len(reason) > 500 {
		return Booking{}, invalid("reason must be at most 500 characters")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback()

	var status string
	var startsAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT status, starts_at
		  FROM cinema.bookings b
		  JOIN cinema.showtimes t ON t.id = b.showtime_id
		 WHERE b.id::text = $1 AND b.user_id = $2
		 FOR UPDATE OF b`, bookingID, userID).Scan(&status, &startsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if status != BookingStatusPending {
		return Booking{}, fmt.Errorf("%w: only an unpaid hold can be cancelled", ErrConflict)
	}
	if !startsAt.After(s.now()) {
		return Booking{}, fmt.Errorf("%w: this showtime has already started", ErrConflict)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE cinema.bookings
		   SET status = 'cancelled',
		       cancelled_at = CURRENT_TIMESTAMP,
		       cancel_reason = $3,
		       updated_at = CURRENT_TIMESTAMP
		 WHERE id::text = $1 AND user_id = $2`, bookingID, userID, reason); err != nil {
		return Booking{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE cinema.booking_seats
		   SET released_at = CURRENT_TIMESTAMP
		 WHERE booking_id::text = $1 AND released_at IS NULL`, bookingID); err != nil {
		return Booking{}, err
	}
	if err := tx.Commit(); err != nil {
		return Booking{}, err
	}
	return s.GetBooking(ctx, userID, bookingID)
}

// ExpireBookings releases unpaid holds whose window passed. It is safe to run
// on every replica because the updates are idempotent and scoped to pending
// rows.
func (s *Service) ExpireBookings(ctx context.Context) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		WITH expired AS (
			SELECT id FROM cinema.bookings
			 WHERE status = 'pending' AND expires_at <= CURRENT_TIMESTAMP
			 FOR UPDATE SKIP LOCKED
		),
		released AS (
			UPDATE cinema.booking_seats bs
			   SET released_at = CURRENT_TIMESTAMP
			  FROM expired e
			 WHERE bs.booking_id = e.id AND bs.released_at IS NULL
			RETURNING bs.booking_id
		)
		UPDATE cinema.bookings b
		   SET status = 'expired', updated_at = CURRENT_TIMESTAMP
		  FROM expired e
		 WHERE b.id = e.id`)
	if err != nil {
		return 0, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}

func expireShowtimeHolds(ctx context.Context, tx *sql.Tx, showtimeID string) error {
	_, err := tx.ExecContext(ctx, `
		WITH expired AS (
			SELECT id FROM cinema.bookings
			 WHERE showtime_id = $1::uuid
			   AND status = 'pending'
			   AND expires_at <= CURRENT_TIMESTAMP
			 FOR UPDATE SKIP LOCKED
		),
		released AS (
			UPDATE cinema.booking_seats bs
			   SET released_at = CURRENT_TIMESTAMP
			  FROM expired e
			 WHERE bs.booking_id = e.id AND bs.released_at IS NULL
			RETURNING bs.booking_id
		)
		UPDATE cinema.bookings b
		   SET status = 'expired', updated_at = CURRENT_TIMESTAMP
		  FROM expired e
		 WHERE b.id = e.id`, showtimeID)
	return err
}
