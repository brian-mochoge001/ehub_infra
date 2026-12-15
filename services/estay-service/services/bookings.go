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

// CreateBooking reserves a published listing for a guest. The listing row is
// locked for the duration of the check, so two simultaneous requests serialize
// on the dates; the exclusion constraint is the final backstop.
func (s *Service) CreateBooking(ctx context.Context, guestUserID, listingID, checkInRaw, checkOutRaw string, guests int, guestNote string) (Booking, error) {
	guestUserID = strings.TrimSpace(guestUserID)
	listingID = strings.TrimSpace(listingID)
	if guestUserID == "" {
		return Booking{}, invalid("authenticated user is required")
	}
	if listingID == "" {
		return Booking{}, invalid("listing_id is required")
	}
	checkIn, checkOut, nights, err := parseStayRange(checkInRaw, checkOutRaw)
	if err != nil {
		return Booking{}, err
	}
	if checkIn.Before(todayUTC()) {
		return Booking{}, invalid("check_in cannot be in the past")
	}
	if guests < 1 || guests > 50 {
		return Booking{}, invalid("guests must be between 1 and 50")
	}
	guestNote = strings.TrimSpace(guestNote)
	if len(guestNote) > 1000 {
		return Booking{}, invalid("guest_note must be at most 1000 characters")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback()

	var (
		status       string
		maxGuests    int
		minNights    int
		maxNights    int
		instantBook  bool
		nightlyPrice float64
		cleaningFee  float64
		hostUserID   string
	)
	err = tx.QueryRowContext(ctx, `
		SELECT l.status, l.max_guests, l.min_nights, l.max_nights, l.instant_book,
		       l.nightly_price::float8, l.cleaning_fee::float8, h.user_id
		  FROM estay.listings l
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE l.id = $1
		 FOR UPDATE OF l`, listingID).
		Scan(&status, &maxGuests, &minNights, &maxNights, &instantBook, &nightlyPrice, &cleaningFee, &hostUserID)
	if err == sql.ErrNoRows {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if status != ListingStatusPublished {
		return Booking{}, fmt.Errorf("%w: listing is not accepting bookings", ErrConflict)
	}
	if hostUserID == guestUserID {
		return Booking{}, invalid("you cannot book your own listing")
	}
	if guests > maxGuests {
		return Booking{}, invalid("the listing sleeps at most %d guests", maxGuests)
	}
	if nights < minNights || nights > maxNights {
		return Booking{}, invalid("this listing accepts stays of %d to %d nights", minNights, maxNights)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE estay.bookings
		   SET status = 'expired', updated_at = CURRENT_TIMESTAMP
		 WHERE listing_id = $1 AND status = 'confirmed'
		   AND payment_status = 'unpaid'
		   AND payment_expires_at IS NOT NULL
		   AND payment_expires_at <= CURRENT_TIMESTAMP`, listingID); err != nil {
		return Booking{}, err
	}

	var occupied bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM estay.bookings
			 WHERE listing_id = $1
			   AND status IN ('pending','confirmed')
			   AND daterange(check_in, check_out, '[)') && daterange($2::date, $3::date, '[)')
		)`, listingID, formatDate(checkIn), formatDate(checkOut)).Scan(&occupied); err != nil {
		return Booking{}, err
	}
	if occupied {
		return Booking{}, fmt.Errorf("%w: those dates are already booked", ErrConflict)
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM estay.calendar_blocks
			 WHERE listing_id = $1
			   AND daterange(start_date, end_date, '[)') && daterange($2::date, $3::date, '[)')
		)`, listingID, formatDate(checkIn), formatDate(checkOut)).Scan(&occupied); err != nil {
		return Booking{}, err
	}
	if occupied {
		return Booking{}, fmt.Errorf("%w: the host has blocked those dates", ErrConflict)
	}

	subtotal, serviceFee, total := quoteBooking(nightlyPrice, cleaningFee, nights, s.feePercent)
	bookingStatus := BookingStatusPending
	var paymentExpiresAt any
	if instantBook {
		bookingStatus = BookingStatusConfirmed
		paymentExpiresAt = s.now().Add(s.holdFor)
	}
	var bookingID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO estay.bookings (
			listing_id, guest_user_id, check_in, check_out, guests, nights,
			nightly_price, subtotal, cleaning_fee, service_fee, total_amount,
			currency, status, guest_note, payment_status, payment_expires_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'KES',$12,$13,'unpaid',$14)
		RETURNING id::text`,
		listingID, guestUserID, formatDate(checkIn), formatDate(checkOut), guests, nights,
		roundMoney(nightlyPrice), subtotal, roundMoney(cleaningFee), serviceFee, total,
		bookingStatus, guestNote, paymentExpiresAt).Scan(&bookingID)
	if err != nil {
		return Booking{}, mapBookingDBError(err)
	}
	if err := tx.Commit(); err != nil {
		return Booking{}, mapBookingDBError(err)
	}
	return s.GetBooking(ctx, guestUserID, bookingID)
}

// QuoteBooking prices a prospective stay without reserving it. The response is
// still authoritative: CreateBooking uses the same nightly/cleaning/service
// fee calculation and snapshots those amounts.
func (s *Service) QuoteBooking(ctx context.Context, listingID, checkInRaw, checkOutRaw string, guests int) (BookingQuote, error) {
	listingID = strings.TrimSpace(listingID)
	if listingID == "" {
		return BookingQuote{}, invalid("listing_id is required")
	}
	checkIn, checkOut, nights, err := parseStayRange(checkInRaw, checkOutRaw)
	if err != nil {
		return BookingQuote{}, err
	}
	if checkIn.Before(todayUTC()) {
		return BookingQuote{}, invalid("check_in cannot be in the past")
	}
	if guests < 1 || guests > 50 {
		return BookingQuote{}, invalid("guests must be between 1 and 50")
	}

	var (
		status       string
		maxGuests    int
		minNights    int
		maxNights    int
		nightlyPrice float64
		cleaningFee  float64
		currency     string
	)
	err = s.db.QueryRowContext(ctx, `
		SELECT l.status, l.max_guests, l.min_nights, l.max_nights,
		       l.nightly_price::float8, l.cleaning_fee::float8, l.currency
		  FROM estay.listings l
		 WHERE l.id = $1`, listingID).
		Scan(&status, &maxGuests, &minNights, &maxNights, &nightlyPrice, &cleaningFee, &currency)
	if err == sql.ErrNoRows || status != ListingStatusPublished {
		return BookingQuote{}, ErrNotFound
	}
	if err != nil {
		return BookingQuote{}, err
	}

	quote := BookingQuote{
		ListingID: listingID, CheckIn: formatDate(checkIn), CheckOut: formatDate(checkOut),
		Guests: guests, Nights: nights, NightlyPrice: roundMoney(nightlyPrice),
		CleaningFee: roundMoney(cleaningFee), Currency: currency,
		MinNights: minNights, MaxNights: maxNights, Available: true,
	}
	if guests > maxGuests {
		quote.Available = false
		quote.Reason = fmt.Sprintf("the listing sleeps at most %d guests", maxGuests)
		return quote, nil
	}
	if nights < minNights || nights > maxNights {
		quote.Available = false
		quote.Reason = fmt.Sprintf("this listing accepts stays of %d to %d nights", minNights, maxNights)
		return quote, nil
	}

	var occupied bool
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM estay.bookings
			 WHERE listing_id = $1
			   AND status IN ('pending','confirmed')
			   AND daterange(check_in, check_out, '[)') && daterange($2::date, $3::date, '[)')
		)`, listingID, formatDate(checkIn), formatDate(checkOut)).Scan(&occupied); err != nil {
		return BookingQuote{}, err
	}
	if occupied {
		quote.Available = false
		quote.Reason = "those dates are already booked"
		return quote, nil
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM estay.calendar_blocks
			 WHERE listing_id = $1
			   AND daterange(start_date, end_date, '[)') && daterange($2::date, $3::date, '[)')
		)`, listingID, formatDate(checkIn), formatDate(checkOut)).Scan(&occupied); err != nil {
		return BookingQuote{}, err
	}
	if occupied {
		quote.Available = false
		quote.Reason = "the host has blocked those dates"
		return quote, nil
	}

	subtotal, serviceFee, total := quoteBooking(nightlyPrice, cleaningFee, nights, s.feePercent)
	quote.Subtotal = subtotal
	quote.ServiceFee = serviceFee
	quote.TotalAmount = total
	return quote, nil
}

func (s *Service) GetBooking(ctx context.Context, callerUserID, bookingID string) (Booking, error) {
	bookingID = strings.TrimSpace(bookingID)
	if bookingID == "" {
		return Booking{}, invalid("booking_id is required")
	}
	booking, err := scanBooking(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		  FROM estay.bookings b
		  JOIN estay.listings l ON l.id = b.listing_id
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE b.id = $1 AND (b.guest_user_id = $2 OR h.user_id = $2)`, bookingColumns),
		bookingID, strings.TrimSpace(callerUserID)))
	if err == sql.ErrNoRows {
		return Booking{}, ErrNotFound
	}
	return booking, err
}

func (s *Service) ListMyBookings(ctx context.Context, guestUserID, status string, limit, offset int) ([]Booking, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && !validBookingStatus(status) {
		return nil, invalid("unknown booking status")
	}
	limit, offset = bookingPage(limit, offset)
	args := []any{strings.TrimSpace(guestUserID)}
	where := "b.guest_user_id = $1"
	if status != "" {
		args = append(args, status)
		where += " AND b.status = $2"
	}
	args = append(args, limit, offset)
	return s.queryBookings(ctx, fmt.Sprintf(`
		SELECT %s
		  FROM estay.bookings b
		  JOIN estay.listings l ON l.id = b.listing_id
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE %s
		 ORDER BY b.check_in DESC, b.created_at DESC
		 LIMIT $%d OFFSET $%d`, bookingColumns, where, len(args)-1, len(args)), args...)
}

func (s *Service) ListHostBookings(ctx context.Context, hostUserID, status string, limit, offset int) ([]Booking, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && !validBookingStatus(status) {
		return nil, invalid("unknown booking status")
	}
	if _, err := s.ensureHost(ctx, strings.TrimSpace(hostUserID)); err != nil {
		return nil, err
	}
	limit, offset = bookingPage(limit, offset)
	args := []any{strings.TrimSpace(hostUserID)}
	where := "h.user_id = $1"
	if status != "" {
		args = append(args, status)
		where += " AND b.status = $2"
	}
	args = append(args, limit, offset)
	return s.queryBookings(ctx, fmt.Sprintf(`
		SELECT %s
		  FROM estay.bookings b
		  JOIN estay.listings l ON l.id = b.listing_id
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE %s
		 ORDER BY b.created_at DESC
		 LIMIT $%d OFFSET $%d`, bookingColumns, where, len(args)-1, len(args)), args...)
}

func (s *Service) ConfirmBooking(ctx context.Context, hostUserID, bookingID string) (Booking, error) {
	return s.hostBookingTransition(ctx, hostUserID, bookingID, BookingStatusConfirmed, "")
}

func (s *Service) DeclineBooking(ctx context.Context, hostUserID, bookingID, reason string) (Booking, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) > 500 {
		return Booking{}, invalid("reason must be at most 500 characters")
	}
	return s.hostBookingTransition(ctx, hostUserID, bookingID, BookingStatusDeclined, reason)
}

func (s *Service) hostBookingTransition(ctx context.Context, hostUserID, bookingID, target, reason string) (Booking, error) {
	hostUserID = strings.TrimSpace(hostUserID)
	bookingID = strings.TrimSpace(bookingID)
	if hostUserID == "" {
		return Booking{}, invalid("authenticated user is required")
	}
	if bookingID == "" {
		return Booking{}, invalid("booking_id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback()
	var status, ownerUserID string
	err = tx.QueryRowContext(ctx, `
		SELECT b.status, h.user_id
		  FROM estay.bookings b
		  JOIN estay.listings l ON l.id = b.listing_id
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE b.id = $1
		 FOR UPDATE OF b`, bookingID).Scan(&status, &ownerUserID)
	if err == sql.ErrNoRows {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if ownerUserID != hostUserID {
		return Booking{}, ErrNotFound
	}
	if status == target {
		if err := tx.Commit(); err != nil {
			return Booking{}, err
		}
		return s.GetBooking(ctx, hostUserID, bookingID)
	}
	if status != BookingStatusPending {
		return Booking{}, fmt.Errorf("%w: booking is already %s", ErrConflict, status)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE estay.bookings
		   SET status = $2, host_note = $3,
		       payment_expires_at = CASE WHEN $2 = 'confirmed'
		         THEN CURRENT_TIMESTAMP + ($4 * INTERVAL '1 minute')
		         ELSE payment_expires_at END,
		       updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1`,
		bookingID, target, reason, int(s.holdFor/time.Minute)); err != nil {
		return Booking{}, err
	}
	if err := tx.Commit(); err != nil {
		return Booking{}, err
	}
	return s.GetBooking(ctx, hostUserID, bookingID)
}

func (s *Service) PayBooking(ctx context.Context, guestUserID, bookingID string) (Booking, error) {
	guestUserID = strings.TrimSpace(guestUserID)
	bookingID = strings.TrimSpace(bookingID)
	if guestUserID == "" || bookingID == "" {
		return Booking{}, invalid("authenticated guest and booking_id are required")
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
	var paymentExpiresAt sql.NullTime
	var checkIn time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT status, payment_status, total_amount::float8, currency,
		       payment_expires_at, check_in
		  FROM estay.bookings
		 WHERE id = $1 AND guest_user_id = $2
		 FOR UPDATE`, bookingID, guestUserID).
		Scan(&status, &paymentStatus, &total, &currency, &paymentExpiresAt, &checkIn)
	if err == sql.ErrNoRows {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if paymentStatus == PaymentStatusPaid {
		if err := tx.Rollback(); err != nil {
			return Booking{}, err
		}
		return s.GetBooking(ctx, guestUserID, bookingID)
	}
	if status == BookingStatusExpired {
		return Booking{}, ErrPaymentExpired
	}
	if status != BookingStatusConfirmed {
		return Booking{}, fmt.Errorf("%w: the host must confirm this booking before payment", ErrConflict)
	}
	if !paymentExpiresAt.Valid || !paymentExpiresAt.Time.After(s.now()) || !checkIn.After(todayUTC()) {
		if _, err := tx.ExecContext(ctx, `
			UPDATE estay.bookings
			   SET status = 'expired', updated_at = CURRENT_TIMESTAMP
			 WHERE id = $1 AND guest_user_id = $2`, bookingID, guestUserID); err != nil {
			return Booking{}, err
		}
		if err := tx.Commit(); err != nil {
			return Booking{}, err
		}
		return Booking{}, ErrPaymentExpired
	}
	if total <= 0 {
		return Booking{}, fmt.Errorf("%w: booking total must be positive", ErrConflict)
	}

	transactionID, err := s.wallet.Debit(
		ctx, guestUserID, total, currency, "estay", bookingID, "estay-booking:"+bookingID)
	if err != nil {
		return Booking{}, err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE estay.bookings
		   SET payment_status = 'paid', payment_transaction_id = $3,
		       paid_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND guest_user_id = $2
		   AND status = 'confirmed' AND payment_status = 'unpaid'`,
		bookingID, guestUserID, transactionID)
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
	return s.GetBooking(ctx, guestUserID, bookingID)
}

func (s *Service) CancelBooking(ctx context.Context, guestUserID, bookingID, reason string) (Booking, error) {
	guestUserID = strings.TrimSpace(guestUserID)
	bookingID = strings.TrimSpace(bookingID)
	reason = strings.TrimSpace(reason)
	if guestUserID == "" {
		return Booking{}, invalid("authenticated user is required")
	}
	if len(reason) > 500 {
		return Booking{}, invalid("reason must be at most 500 characters")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback()
	var status, paymentStatus string
	var checkIn time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT status, payment_status, check_in FROM estay.bookings
		 WHERE id = $1 AND guest_user_id = $2
		 FOR UPDATE`, bookingID, guestUserID).Scan(&status, &paymentStatus, &checkIn)
	if err == sql.ErrNoRows {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if status != BookingStatusPending && status != BookingStatusConfirmed {
		return Booking{}, fmt.Errorf("%w: booking is already %s", ErrConflict, status)
	}
	if paymentStatus == PaymentStatusPaid {
		return Booking{}, fmt.Errorf("%w: a paid stay requires a refund before cancellation", ErrConflict)
	}
	if !checkIn.After(todayUTC()) {
		return Booking{}, fmt.Errorf("%w: a stay can no longer be cancelled after check-in", ErrConflict)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE estay.bookings
		   SET status = 'cancelled', cancelled_at = CURRENT_TIMESTAMP,
		       cancelled_by = 'guest', cancel_reason = $2
		 WHERE id = $1`, bookingID, reason); err != nil {
		return Booking{}, err
	}
	if err := tx.Commit(); err != nil {
		return Booking{}, err
	}
	return s.GetBooking(ctx, guestUserID, bookingID)
}

// CompletePastStays closes confirmed reservations whose checkout has passed.
// It is a housekeeping sweep, not a life-cycle trigger: it does not move money
// or notify anyone.
func (s *Service) CompletePastStays(ctx context.Context) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE estay.bookings
		   SET status = 'completed'
		 WHERE status = 'confirmed' AND payment_status = 'paid'
		   AND check_out <= CURRENT_DATE`)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *Service) ExpireUnpaidBookings(ctx context.Context) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE estay.bookings
		   SET status = 'expired', updated_at = CURRENT_TIMESTAMP
		 WHERE status = 'confirmed' AND payment_status = 'unpaid'
		   AND payment_expires_at IS NOT NULL
		   AND payment_expires_at <= CURRENT_TIMESTAMP`)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *Service) queryBookings(ctx context.Context, query string, args ...any) ([]Booking, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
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
	return bookings, rows.Err()
}

func scanBooking(scanner interface{ Scan(...any) error }) (Booking, error) {
	var booking Booking
	var paidAt, paymentExpiresAt sql.NullTime
	err := scanner.Scan(
		&booking.ID, &booking.ListingID, &booking.ListingTitle, &booking.City,
		&booking.HostID, &booking.HostName, &booking.GuestUserID,
		&booking.CheckIn, &booking.CheckOut, &booking.Guests, &booking.Nights,
		&booking.NightlyPrice, &booking.Subtotal, &booking.CleaningFee,
		&booking.ServiceFee, &booking.TotalAmount, &booking.Currency,
		&booking.Status, &booking.GuestNote, &booking.HostNote,
		&booking.PaymentStatus, &booking.PaymentTransactionID, &paidAt,
		&paymentExpiresAt, &booking.CreatedAt, &booking.UpdatedAt,
	)
	if paidAt.Valid {
		booking.PaidAt = &paidAt.Time
	}
	if paymentExpiresAt.Valid {
		booking.PaymentExpiresAt = &paymentExpiresAt.Time
	}
	return booking, err
}

func bookingPage(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// quoteBooking is the single pricing path for a stay. Guests see exactly what
// the server stores: nightly subtotal, platform fee on the subtotal, passed-
// through cleaning fee, all rounded to cents in KES.
func quoteBooking(nightlyPrice, cleaningFee float64, nights int, feePercent float64) (subtotal, serviceFee, total float64) {
	subtotal = roundMoney(nightlyPrice * float64(nights))
	serviceFee = roundMoney(subtotal * feePercent / 100)
	total = roundMoney(subtotal + cleaningFee + serviceFee)
	return subtotal, serviceFee, total
}

func mapBookingDBError(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		switch string(pqErr.Code) {
		case "23P01": // exclusion_violation (bookings_no_overlap)
			return fmt.Errorf("%w: those dates are no longer available", ErrConflict)
		case "23503": // foreign_key_violation
			return ErrNotFound
		}
	}
	return err
}
