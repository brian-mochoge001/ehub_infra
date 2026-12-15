package services

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// GetListingAvailability returns blackout and booked ranges for a published
// listing. `from`/`to` are optional; the default window is the next 90 days.
func (s *Service) GetListingAvailability(ctx context.Context, listingID, fromRaw, toRaw string) ([]CalendarBlock, int, int, error) {
	listingID = strings.TrimSpace(listingID)
	if listingID == "" {
		return nil, 0, 0, invalid("listing_id is required")
	}
	from, to, err := parseCalendarRange(fromRaw, toRaw)
	if err != nil {
		return nil, 0, 0, err
	}
	var status string
	var minNights, maxNights int
	err = s.db.QueryRowContext(ctx, `SELECT status, min_nights, max_nights FROM estay.listings WHERE id = $1`, listingID).
		Scan(&status, &minNights, &maxNights)
	if err == sql.ErrNoRows || status != ListingStatusPublished {
		return nil, 0, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, 0, err
	}
	blocks, err := s.loadBlocks(ctx, listingID, from, to, false)
	return blocks, minNights, maxNights, err
}

// ListHostCalendar returns the host's own view: blackouts plus live bookings,
// with the booking id attached so the dashboard can navigate to it.
func (s *Service) ListHostCalendar(ctx context.Context, userID, listingID, fromRaw, toRaw string) ([]CalendarBlock, []Booking, error) {
	listing, err := s.GetHostListing(ctx, userID, listingID)
	if err != nil {
		return nil, nil, err
	}
	from, to, err := parseCalendarRange(fromRaw, toRaw)
	if err != nil {
		return nil, nil, err
	}
	blocks, err := s.loadBlocks(ctx, listing.ID, from, to, true)
	if err != nil {
		return nil, nil, err
	}
	bookings, err := s.queryBookings(ctx, fmt.Sprintf(`
		SELECT %s
		  FROM estay.bookings b
		  JOIN estay.listings l ON l.id = b.listing_id
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE b.listing_id = $1
		   AND b.status IN ('pending','confirmed','completed')
		   AND daterange(b.check_in, b.check_out, '[)') && daterange($2::date, $3::date, '[)')
		 ORDER BY b.check_in`, bookingColumns), listing.ID, formatDate(from), formatDate(to))
	return blocks, bookings, err
}

func (s *Service) loadBlocks(ctx context.Context, listingID string, from, to time.Time, includeBookingID bool) ([]CalendarBlock, error) {
	blocks := make([]CalendarBlock, 0)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, start_date, end_date, note
		  FROM estay.calendar_blocks
		 WHERE listing_id = $1
		   AND daterange(start_date, end_date, '[)') && daterange($2::date, $3::date, '[)')
		 ORDER BY start_date`, listingID, formatDate(from), formatDate(to))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var block CalendarBlock
		var start, end time.Time
		if err := rows.Scan(&block.ID, &start, &end, &block.Note); err != nil {
			rows.Close()
			return nil, err
		}
		block.StartDate = formatDate(start)
		block.EndDate = formatDate(end)
		block.Kind = CalendarKindBlocked
		blocks = append(blocks, block)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	bookingRows, err := s.db.QueryContext(ctx, `
		SELECT id::text, check_in, check_out
		  FROM estay.bookings
		 WHERE listing_id = $1
		   AND status IN ('pending','confirmed')
		   AND daterange(check_in, check_out, '[)') && daterange($2::date, $3::date, '[)')
		 ORDER BY check_in`, listingID, formatDate(from), formatDate(to))
	if err != nil {
		return nil, err
	}
	defer bookingRows.Close()
	for bookingRows.Next() {
		var id string
		var start, end time.Time
		if err := bookingRows.Scan(&id, &start, &end); err != nil {
			return nil, err
		}
		if !includeBookingID {
			id = ""
		}
		blocks = append(blocks, CalendarBlock{
			ID: id, StartDate: formatDate(start), EndDate: formatDate(end), Kind: CalendarKindBooked,
		})
	}
	return blocks, bookingRows.Err()
}

func (s *Service) AddCalendarBlock(ctx context.Context, userID, listingID, startRaw, endRaw, note string) (CalendarBlock, error) {
	start, end, err := parseCalendarDates(startRaw, endRaw)
	if err != nil {
		return CalendarBlock{}, err
	}
	note = strings.TrimSpace(note)
	if len(note) > 200 {
		return CalendarBlock{}, invalid("note must be at most 200 characters")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CalendarBlock{}, err
	}
	defer tx.Rollback()
	if _, err := s.requireListingOwnerTx(ctx, tx, userID, listingID); err != nil {
		return CalendarBlock{}, err
	}
	var booked bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM estay.bookings
			 WHERE listing_id = $1
			   AND status IN ('pending','confirmed')
			   AND daterange(check_in, check_out, '[)') && daterange($2::date, $3::date, '[)')
		)`, listingID, formatDate(start), formatDate(end)).Scan(&booked); err != nil {
		return CalendarBlock{}, err
	}
	if booked {
		return CalendarBlock{}, fmt.Errorf("%w: the range overlaps a live booking", ErrConflict)
	}
	var blockID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO estay.calendar_blocks (listing_id, start_date, end_date, note)
		VALUES ($1,$2,$3,$4) RETURNING id::text`,
		listingID, formatDate(start), formatDate(end), note).Scan(&blockID); err != nil {
		return CalendarBlock{}, err
	}
	if err := tx.Commit(); err != nil {
		return CalendarBlock{}, err
	}
	return CalendarBlock{
		ID: blockID, StartDate: formatDate(start), EndDate: formatDate(end),
		Kind: CalendarKindBlocked, Note: note,
	}, nil
}

func (s *Service) DeleteCalendarBlock(ctx context.Context, userID, listingID, blockID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := s.requireListingOwnerTx(ctx, tx, userID, listingID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM estay.calendar_blocks WHERE id = $1 AND listing_id = $2`, blockID, listingID)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func parseCalendarRange(fromRaw, toRaw string) (time.Time, time.Time, error) {
	if strings.TrimSpace(fromRaw) == "" && strings.TrimSpace(toRaw) == "" {
		from := todayUTC()
		return from, from.AddDate(0, 0, 90), nil
	}
	return parseCalendarDates(fromRaw, toRaw)
}

func parseCalendarDates(fromRaw, toRaw string) (time.Time, time.Time, error) {
	from, err := parseDate(fromRaw, "from")
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := parseDate(toRaw, "to")
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, invalid("to must be after from")
	}
	if int(to.Sub(from).Hours()/24) > 366 {
		return time.Time{}, time.Time{}, invalid("calendar window cannot exceed 366 days")
	}
	return from, to, nil
}
