package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const bookingColumns = `
	b.id::text, b.user_id, b.trip_id::text, t.mode, t.provider_name,
	t.origin, t.destination, t.departure_at, t.arrival_at,
	b.passenger_count, b.total_amount::float8, b.currency,
	b.status, b.payment_status, b.payment_transaction_id, b.paid_at,
	b.expires_at, b.created_at`

func scanBooking(row rowScanner) (Booking, error) {
	var booking Booking
	var paidAt sql.NullTime
	err := row.Scan(
		&booking.ID, &booking.UserID, &booking.TripID, &booking.Mode,
		&booking.ProviderName, &booking.Origin, &booking.Destination,
		&booking.DepartureAt, &booking.ArrivalAt, &booking.PassengerCount,
		&booking.TotalAmount, &booking.Currency, &booking.Status,
		&booking.PaymentStatus, &booking.PaymentTransactionID, &paidAt,
		&booking.ExpiresAt, &booking.CreatedAt,
	)
	if paidAt.Valid {
		booking.PaidAt = &paidAt.Time
	}
	return booking, err
}

func (s *Service) bookingSeats(ctx context.Context, bookingID string) ([]BookingSeat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT seat_code, seat_type, fare_tier_key, fare_tier_name, price::float8
		  FROM travel.booking_seats
		 WHERE booking_id::text = $1
		 ORDER BY seat_code`, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seats := make([]BookingSeat, 0)
	for rows.Next() {
		var seat BookingSeat
		if err := rows.Scan(
			&seat.Code, &seat.SeatType, &seat.FareTierKey,
			&seat.FareTierName, &seat.Price,
		); err != nil {
			return nil, err
		}
		seats = append(seats, seat)
	}
	return seats, rows.Err()
}

func (s *Service) GetBooking(ctx context.Context, userID, bookingID string) (Booking, error) {
	userID = strings.TrimSpace(userID)
	bookingID = strings.TrimSpace(bookingID)
	if userID == "" || bookingID == "" {
		return Booking{}, invalid("authenticated user and booking_id are required")
	}
	booking, err := scanBooking(s.db.QueryRowContext(ctx, `
		SELECT `+bookingColumns+`
		  FROM travel.bookings b
		  JOIN travel.trips t ON t.id = b.trip_id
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
	switch status {
	case "", BookingStatusPending, BookingStatusConfirmed, BookingStatusCancelled, BookingStatusExpired:
	default:
		return nil, invalid("unknown booking status")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+bookingColumns+`
		  FROM travel.bookings b
		  JOIN travel.trips t ON t.id = b.trip_id
		 WHERE b.user_id = $1
		   AND ($2 = '' OR b.status = $2)
		 ORDER BY b.created_at DESC
		 LIMIT $3 OFFSET $4`,
		userID, status, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, err
	}
	bookings := make([]Booking, 0)
	for rows.Next() {
		booking, err := scanBooking(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		bookings = append(bookings, booking)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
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

func (s *Service) CreateBooking(
	ctx context.Context,
	userID, tripID, fareTierKey string,
	rawSeatCodes []string,
	passengerCount int,
) (Booking, error) {
	userID = strings.TrimSpace(userID)
	tripID = strings.TrimSpace(tripID)
	fareTierKey = strings.ToLower(strings.TrimSpace(fareTierKey))
	if userID == "" {
		return Booking{}, invalid("authenticated user is required")
	}
	if tripID == "" {
		return Booking{}, invalid("trip_id is required")
	}
	if !validKey(fareTierKey) {
		return Booking{}, invalid("fare_tier_key is invalid")
	}
	seatCodes, err := NormalizeSeatCodes(rawSeatCodes, passengerCount)
	if err != nil {
		return Booking{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback()

	var status string
	var departureAt time.Time
	var currency string
	err = tx.QueryRowContext(ctx, `
		SELECT status, departure_at, currency
		  FROM travel.trips
		 WHERE id::text = $1
		 FOR UPDATE`, tripID).Scan(&status, &departureAt, &currency)
	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if status != TripStatusScheduled || !departureAt.After(s.now()) {
		return Booking{}, fmt.Errorf("%w: this trip is no longer available for booking", ErrConflict)
	}
	if err := expireTripHolds(ctx, tx, tripID); err != nil {
		return Booking{}, err
	}

	var total float64
	selected := make([]BookingSeat, 0, len(seatCodes))
	for _, code := range seatCodes {
		var seat BookingSeat
		err := tx.QueryRowContext(ctx, `
			SELECT seat_code, seat_type, fare_tier_key, fare_tier_name, price::float8
			  FROM travel.trip_seats
			 WHERE trip_id::text = $1 AND seat_code = $2`, tripID, code).Scan(
			&seat.Code, &seat.SeatType, &seat.FareTierKey,
			&seat.FareTierName, &seat.Price,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return Booking{}, invalid("seat %s does not exist on this trip", code)
		}
		if err != nil {
			return Booking{}, err
		}
		if seat.FareTierKey != fareTierKey {
			return Booking{}, invalid("all selected seats must belong to fare tier %s", fareTierKey)
		}
		var occupied bool
		err = tx.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1
				  FROM travel.booking_seats bs
				  JOIN travel.bookings b ON b.id = bs.booking_id
				 WHERE bs.trip_id = $1::uuid
				   AND bs.seat_code = $2
				   AND bs.released_at IS NULL
				   AND (b.status = 'confirmed'
				        OR (b.status = 'pending' AND b.expires_at > CURRENT_TIMESTAMP))
			)`, tripID, code).Scan(&occupied)
		if err != nil {
			return Booking{}, err
		}
		if occupied {
			return Booking{}, fmt.Errorf("%w: seat %s is no longer available", ErrConflict, code)
		}
		seat.Price = roundMoney(seat.Price)
		total += seat.Price
		selected = append(selected, seat)
	}

	expiresAt := s.now().Add(s.holdFor)
	var bookingID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO travel.bookings (
			user_id, trip_id, passenger_count, status, total_amount,
			currency, expires_at
		) VALUES ($1,$2::uuid,$3,'pending',$4,$5,$6)
		RETURNING id::text`,
		userID, tripID, passengerCount, roundMoney(total), currency, expiresAt).Scan(&bookingID)
	if err != nil {
		return Booking{}, err
	}
	for _, seat := range selected {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO travel.booking_seats (
				booking_id, trip_id, seat_code, seat_type,
				fare_tier_key, fare_tier_name, price
			) VALUES ($1::uuid,$2::uuid,$3,$4,$5,$6,$7)`,
			bookingID, tripID, seat.Code, seat.SeatType,
			seat.FareTierKey, seat.FareTierName, seat.Price); err != nil {
			return Booking{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Booking{}, err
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
	var expiresAt, departureAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT b.status, b.payment_status, b.total_amount::float8, b.currency,
		       b.expires_at, t.departure_at
		  FROM travel.bookings b
		  JOIN travel.trips t ON t.id = b.trip_id
		 WHERE b.id::text = $1 AND b.user_id = $2
		 FOR UPDATE OF b`, bookingID, userID).
		Scan(&status, &paymentStatus, &total, &currency, &expiresAt, &departureAt)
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
	if !expiresAt.After(s.now()) || !departureAt.After(s.now()) {
		if _, err := tx.ExecContext(ctx, `
			UPDATE travel.booking_seats
			   SET released_at = CURRENT_TIMESTAMP
			 WHERE booking_id::text = $1 AND released_at IS NULL`, bookingID); err != nil {
			return Booking{}, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE travel.bookings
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
		ctx, userID, total, currency, "travel", bookingID, "travel-booking:"+bookingID)
	if err != nil {
		return Booking{}, err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE travel.bookings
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
	if userID == "" || bookingID == "" {
		return Booking{}, invalid("authenticated user and booking_id are required")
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
	var departureAt time.Time
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT b.status, t.departure_at, b.expires_at
		  FROM travel.bookings b
		  JOIN travel.trips t ON t.id = b.trip_id
		 WHERE b.id::text = $1 AND b.user_id = $2
		 FOR UPDATE OF b`, bookingID, userID).Scan(&status, &departureAt, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if status != BookingStatusPending {
		return Booking{}, fmt.Errorf("%w: only an unpaid hold can be cancelled", ErrConflict)
	}
	if !expiresAt.After(s.now()) {
		if _, err := tx.ExecContext(ctx, `
			UPDATE travel.booking_seats
			   SET released_at = CURRENT_TIMESTAMP
			 WHERE booking_id::text = $1 AND released_at IS NULL`, bookingID); err != nil {
			return Booking{}, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE travel.bookings
			   SET status = 'expired', updated_at = CURRENT_TIMESTAMP
			 WHERE id::text = $1 AND user_id = $2`, bookingID, userID); err != nil {
			return Booking{}, err
		}
		if err := tx.Commit(); err != nil {
			return Booking{}, err
		}
		return Booking{}, fmt.Errorf("%w: this seat hold has expired", ErrConflict)
	}
	if !departureAt.After(s.now()) {
		return Booking{}, fmt.Errorf("%w: this trip has already departed", ErrConflict)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE travel.bookings
		   SET status = 'cancelled', cancelled_at = CURRENT_TIMESTAMP,
		       cancel_reason = $3, updated_at = CURRENT_TIMESTAMP
		 WHERE id::text = $1 AND user_id = $2`, bookingID, userID, reason); err != nil {
		return Booking{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE travel.booking_seats
		   SET released_at = CURRENT_TIMESTAMP
		 WHERE booking_id::text = $1 AND released_at IS NULL`, bookingID); err != nil {
		return Booking{}, err
	}
	if err := tx.Commit(); err != nil {
		return Booking{}, err
	}
	return s.GetBooking(ctx, userID, bookingID)
}

func (s *Service) ExpireBookings(ctx context.Context) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		WITH expired AS (
			SELECT id FROM travel.bookings
			 WHERE status = 'pending' AND expires_at <= CURRENT_TIMESTAMP
			 FOR UPDATE SKIP LOCKED
		),
		released AS (
			UPDATE travel.booking_seats bs
			   SET released_at = CURRENT_TIMESTAMP
			  FROM expired e
			 WHERE bs.booking_id = e.id AND bs.released_at IS NULL
			RETURNING bs.booking_id
		)
		UPDATE travel.bookings b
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

func expireTripHolds(ctx context.Context, tx *sql.Tx, tripID string) error {
	_, err := tx.ExecContext(ctx, `
		WITH expired AS (
			SELECT id FROM travel.bookings
			 WHERE trip_id = $1::uuid
			   AND status = 'pending'
			   AND expires_at <= CURRENT_TIMESTAMP
			 FOR UPDATE SKIP LOCKED
		),
		released AS (
			UPDATE travel.booking_seats bs
			   SET released_at = CURRENT_TIMESTAMP
			  FROM expired e
			 WHERE bs.booking_id = e.id AND bs.released_at IS NULL
			RETURNING bs.booking_id
		)
		UPDATE travel.bookings b
		   SET status = 'expired', updated_at = CURRENT_TIMESTAMP
		  FROM expired e
		 WHERE b.id = e.id`, tripID)
	return err
}
