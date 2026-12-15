package services

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"ehub/platform/auth"

	"github.com/lib/pq"
)

// Service owns the estay domain. It is transport-agnostic: HTTP, gRPC and the
// merchant BFF all reach it through the gateway or the direct handlers.
type Service struct {
	db         *sql.DB
	feePercent float64
	now        func() time.Time
	merchants  MerchantDirectory
	wallet     PaymentSource
	holdFor    time.Duration
}

// New builds the Estay service. The optional merchant directory is the vendor
// registry used to enforce the host onboarding gate; when it is absent, link
// and publish operations fail closed.
func New(db *sql.DB, feePercent float64, wallet PaymentSource, holdMinutes int, directories ...MerchantDirectory) *Service {
	if feePercent < 0 || feePercent > 100 {
		feePercent = 5
	}
	var directory MerchantDirectory
	for _, candidate := range directories {
		if candidate != nil {
			directory = candidate
			break
		}
	}
	if holdMinutes < 1 || holdMinutes > 120 {
		holdMinutes = 15
	}
	return &Service{
		db: db, feePercent: feePercent, now: time.Now, merchants: directory,
		wallet: wallet, holdFor: time.Duration(holdMinutes) * time.Minute,
	}
}

// listingColumns is shared by every listing query so the scan order cannot
// drift between public search, host management and post-mutation reads.
const listingColumns = `
	l.id::text,
	l.host_id::text,
	h.display_name,
	l.title,
	l.summary,
	l.description,
	l.property_type,
	l.address_line1,
	l.address_line2,
	l.city,
	l.region,
	l.country,
	l.postal_code,
	COALESCE(l.latitude, 0)::float8,
	COALESCE(l.longitude, 0)::float8,
	l.max_guests,
	l.bedrooms,
	l.beds,
	l.bathrooms::float8,
	l.nightly_price::float8,
	l.cleaning_fee::float8,
	l.currency,
	l.min_nights,
	l.max_nights,
	l.instant_book,
	l.status,
	l.rating::float8,
	l.review_count,
	l.published_at,
	l.created_at,
	l.updated_at`

const bookingColumns = `
	b.id::text,
	b.listing_id::text,
	l.title,
	l.city,
	h.id::text,
	h.display_name,
	b.guest_user_id,
	b.check_in,
	b.check_out,
	b.guests,
	b.nights,
	b.nightly_price::float8,
	b.subtotal::float8,
	b.cleaning_fee::float8,
	b.service_fee::float8,
	b.total_amount::float8,
	b.currency,
	b.status,
	b.guest_note,
	b.host_note,
	b.payment_status,
	b.payment_transaction_id,
	b.paid_at,
	b.payment_expires_at,
	b.created_at,
	b.updated_at`

// GetHostProfile returns the caller's host profile, creating an empty one on
// first use so a guest can become a host without a separate onboarding step.
func (s *Service) GetHostProfile(ctx context.Context, userID string) (HostProfile, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return HostProfile{}, invalid("authenticated user is required")
	}
	if _, err := s.ensureHost(ctx, userID); err != nil {
		return HostProfile{}, err
	}
	var profile HostProfile
	err := s.db.QueryRowContext(ctx, `
		SELECT user_id, display_name, bio, COALESCE(merchant_id, ''), created_at, updated_at
		  FROM estay.hosts
		 WHERE user_id = $1`, userID).
		Scan(&profile.UserID, &profile.DisplayName, &profile.Bio, &profile.MerchantID, &profile.CreatedAt, &profile.UpdatedAt)
	if err != nil {
		return HostProfile{}, err
	}
	return profile, nil
}

func (s *Service) UpdateHostProfile(ctx context.Context, userID, displayName, bio string) (HostProfile, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return HostProfile{}, invalid("authenticated user is required")
	}
	displayName = strings.TrimSpace(displayName)
	bio = strings.TrimSpace(bio)
	if displayName == "" || len(displayName) > 120 {
		return HostProfile{}, invalid("display_name must be between 1 and 120 characters")
	}
	if len(bio) > 1000 {
		return HostProfile{}, invalid("bio must be at most 1000 characters")
	}
	if _, err := s.ensureHost(ctx, userID); err != nil {
		return HostProfile{}, err
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE estay.hosts SET display_name = $2, bio = $3 WHERE user_id = $1`,
		userID, displayName, bio)
	if err != nil {
		return HostProfile{}, err
	}
	return s.GetHostProfile(ctx, userID)
}

// LinkHostMerchant binds the host workspace to a vendor store owned by the same
// user. Linking is allowed while the merchant is still pending so the host can
// prepare drafts; the approval gate is enforced when a listing is published.
// An empty merchantID unlinks the store, but only after every listing has been
// paused or archived.
func (s *Service) LinkHostMerchant(ctx context.Context, userID, merchantID string) (HostProfile, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return HostProfile{}, invalid("authenticated user is required")
	}
	if _, err := s.ensureHost(ctx, userID); err != nil {
		return HostProfile{}, err
	}

	merchantID = strings.TrimSpace(merchantID)
	if merchantID == "" {
		var published int
		if err := s.db.QueryRowContext(ctx, `
			SELECT count(*)
			  FROM estay.listings l
			  JOIN estay.hosts h ON h.id = l.host_id
			 WHERE h.user_id = $1 AND l.status = $2`,
			userID, ListingStatusPublished).Scan(&published); err != nil {
			return HostProfile{}, err
		}
		if published > 0 {
			return HostProfile{}, fmt.Errorf("%w: pause or archive every published listing before unlinking a vendor store", ErrConflict)
		}
		if _, err := s.db.ExecContext(ctx, `
			UPDATE estay.hosts SET merchant_id = NULL, updated_at = CURRENT_TIMESTAMP
			 WHERE user_id = $1`, userID); err != nil {
			return HostProfile{}, err
		}
		return s.GetHostProfile(ctx, userID)
	}

	if len(merchantID) > 200 {
		return HostProfile{}, invalid("merchant_id is too long")
	}
	if s.merchants == nil {
		return HostProfile{}, fmt.Errorf("%w: merchant verification is not configured", ErrNotApproved)
	}
	if _, err := s.merchants.OwnedMerchant(ctx, auth.SessionTokenFromContext(ctx), merchantID); err != nil {
		return HostProfile{}, err
	}
	if _, err := s.db.ExecContext(ctx, `
		UPDATE estay.hosts SET merchant_id = $2, updated_at = CURRENT_TIMESTAMP
		 WHERE user_id = $1`, userID, merchantID); err != nil {
		return HostProfile{}, err
	}
	return s.GetHostProfile(ctx, userID)
}

// requirePublishAccess is the live approval gate. It re-checks the merchant's
// current verification and eStay capability instead of trusting a value copied
// at link time, so a suspended store cannot publish a new listing.
func (s *Service) requirePublishAccess(ctx context.Context, userID string) error {
	if s.merchants == nil {
		return fmt.Errorf("%w: merchant verification is not configured", ErrNotApproved)
	}
	var merchantID string
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(merchant_id, '') FROM estay.hosts WHERE user_id = $1`, userID).Scan(&merchantID)
	if err == sql.ErrNoRows || (err == nil && strings.TrimSpace(merchantID) == "") {
		return fmt.Errorf("%w: link an approved vendor store before publishing", ErrNotApproved)
	}
	if err != nil {
		return err
	}
	token := auth.SessionTokenFromContext(ctx)
	if token == "" {
		return fmt.Errorf("%w: a valid session is required to publish", ErrNotApproved)
	}
	_, err = s.merchants.PublishAccess(ctx, token, merchantID)
	return err
}

// ensureHost inserts the minimal host row and returns its id and display name.
func (s *Service) ensureHost(ctx context.Context, userID string) (string, error) {
	var hostID string
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO estay.hosts (user_id, display_name)
		VALUES ($1, 'Host')
		ON CONFLICT (user_id) DO NOTHING`, userID)
	if err != nil {
		return "", err
	}
	err = s.db.QueryRowContext(ctx, `SELECT id::text FROM estay.hosts WHERE user_id = $1`, userID).Scan(&hostID)
	return hostID, err
}

func (s *Service) ensureHostTx(ctx context.Context, tx *sql.Tx, userID string) (string, error) {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO estay.hosts (user_id, display_name)
		VALUES ($1, 'Host')
		ON CONFLICT (user_id) DO NOTHING`, userID); err != nil {
		return "", err
	}
	var hostID string
	err := tx.QueryRowContext(ctx, `SELECT id::text FROM estay.hosts WHERE user_id = $1`, userID).Scan(&hostID)
	return hostID, err
}

func (s *Service) ListAmenities(ctx context.Context) ([]Amenity, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT key, label, category FROM estay.amenities
		 ORDER BY sort_order, key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	amenities := make([]Amenity, 0)
	for rows.Next() {
		var amenity Amenity
		if err := rows.Scan(&amenity.Key, &amenity.Label, &amenity.Category); err != nil {
			return nil, err
		}
		amenities = append(amenities, amenity)
	}
	return amenities, rows.Err()
}

// ListListings is the public search. Only published listings are visible, and
// when dates are supplied the listing must be free for the whole range.
func (s *Service) ListListings(ctx context.Context, filter ListingFilter) ([]Listing, error) {
	filter.Query = strings.TrimSpace(filter.Query)
	filter.City = strings.TrimSpace(filter.City)
	filter.Country = strings.TrimSpace(filter.Country)
	filter.PropertyType = strings.ToLower(strings.TrimSpace(filter.PropertyType))
	filter.HostID = strings.TrimSpace(filter.HostID)
	filter.Sort = strings.ToLower(strings.TrimSpace(filter.Sort))
	filter.AmenityKeys = uniqueStrings(filter.AmenityKeys)
	if filter.PropertyType != "" && !validPropertyTypes[filter.PropertyType] {
		return nil, invalid("unknown property type")
	}
	if filter.Guests < 0 || filter.MinPrice < 0 || filter.MaxPrice < 0 ||
		filter.Bedrooms < 0 || filter.Beds < 0 || filter.Bathrooms < 0 {
		return nil, invalid("guests, rooms and prices cannot be negative")
	}
	if filter.MaxPrice > 0 && filter.MinPrice > filter.MaxPrice {
		return nil, invalid("min_price cannot exceed max_price")
	}
	if filter.Limit <= 0 {
		filter.Limit = 20
	}
	if filter.Limit > 50 {
		filter.Limit = 50
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	if filter.Sort == "" {
		filter.Sort = "newest"
	}
	switch filter.Sort {
	case "newest", "price_asc", "price_desc", "rating", "distance":
	default:
		return nil, invalid("unknown listing sort")
	}

	hasLatitude := filter.Latitude != 0
	hasLongitude := filter.Longitude != 0
	if hasLatitude != hasLongitude {
		return nil, invalid("latitude and longitude must be supplied together")
	}
	if filter.Latitude < -90 || filter.Latitude > 90 || filter.Longitude < -180 || filter.Longitude > 180 {
		return nil, invalid("latitude/longitude are out of range")
	}
	if filter.RadiusKm < 0 || filter.RadiusKm > 500 {
		return nil, invalid("radius_km must be between 0 and 500")
	}
	if filter.Sort == "distance" && !hasLatitude {
		return nil, invalid("distance sort requires latitude and longitude")
	}

	checkIn, checkOut, nights, err := optionalStayRange(filter.CheckIn, filter.CheckOut)
	if err != nil {
		return nil, err
	}

	args := make([]any, 0, 20)
	where := []string{"l.status = 'published'"}
	add := func(clause string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(clause, len(args)))
	}
	if filter.Query != "" {
		add("(l.title ILIKE '%%' || $%d || '%%' OR l.summary ILIKE '%%' || $%d || '%%' OR l.description ILIKE '%%' || $%d || '%%' OR l.city ILIKE '%%' || $%d || '%%' OR l.region ILIKE '%%' || $%d || '%%' OR h.display_name ILIKE '%%' || $%d || '%%')", filter.Query)
	}
	if filter.City != "" {
		add("l.city ILIKE $%d", filter.City)
	}
	if filter.Country != "" {
		add("l.country ILIKE $%d", filter.Country)
	}
	if filter.PropertyType != "" {
		add("l.property_type = $%d", filter.PropertyType)
	}
	if filter.HostID != "" {
		add("l.host_id::text = $%d", filter.HostID)
	}
	if filter.Guests > 0 {
		add("l.max_guests >= $%d", filter.Guests)
	}
	if filter.Bedrooms > 0 {
		add("l.bedrooms >= $%d", filter.Bedrooms)
	}
	if filter.Beds > 0 {
		add("l.beds >= $%d", filter.Beds)
	}
	if filter.Bathrooms > 0 {
		add("l.bathrooms >= $%d", filter.Bathrooms)
	}
	if filter.MinPrice > 0 {
		add("l.nightly_price >= $%d", filter.MinPrice)
	}
	if filter.MaxPrice > 0 {
		add("l.nightly_price <= $%d", filter.MaxPrice)
	}
	if filter.InstantBook {
		where = append(where, "l.instant_book = TRUE")
	}
	if len(filter.AmenityKeys) > 0 {
		// Amenity filters are conjunctive: a listing must have every requested
		// key, not just one of them. The UI's filter sheet allows multiple
		// selections, and a match on only one would return misleading results.
		args = append(args, pq.Array(filter.AmenityKeys))
		n := len(args)
		where = append(where, fmt.Sprintf(`(
			SELECT COUNT(DISTINCT la.amenity_key)
			  FROM estay.listing_amenities la
			 WHERE la.listing_id = l.id
			   AND la.amenity_key = ANY($%d)
		) = (SELECT COUNT(DISTINCT k) FROM unnest($%d) AS t(k))`, n, n))
	}
	if !checkIn.IsZero() {
		args = append(args, formatDate(checkIn), formatDate(checkOut), nights)
		dateArg := len(args) - 2
		nightArg := len(args)
		where = append(where,
			fmt.Sprintf("NOT EXISTS (SELECT 1 FROM estay.bookings b WHERE b.listing_id = l.id AND b.status IN ('pending','confirmed') AND daterange(b.check_in, b.check_out, '[)') && daterange($%d::date, $%d::date, '[)'))", dateArg, dateArg+1),
			fmt.Sprintf("NOT EXISTS (SELECT 1 FROM estay.calendar_blocks c WHERE c.listing_id = l.id AND daterange(c.start_date, c.end_date, '[)') && daterange($%d::date, $%d::date, '[)'))", dateArg, dateArg+1),
			fmt.Sprintf("$%d >= l.min_nights AND $%d <= l.max_nights", nightArg, nightArg),
		)
	}

	distanceExpr := ""
	if hasLatitude {
		args = append(args, filter.Latitude, filter.Longitude)
		latArg := len(args) - 1
		lngArg := len(args)
		distanceExpr = fmt.Sprintf(`(6371.0088 * acos(least(1, greatest(-1,
			cos(radians($%d)) * cos(radians(l.latitude)) *
			cos(radians(l.longitude) - radians($%d)) +
			sin(radians($%d)) * sin(radians(l.latitude))))))`, latArg, lngArg, latArg)
		if filter.RadiusKm > 0 {
			args = append(args, filter.RadiusKm)
			where = append(where, fmt.Sprintf("%s <= $%d", distanceExpr, len(args)))
		}
	}

	orderBy := "l.created_at DESC"
	switch filter.Sort {
	case "price_asc":
		orderBy = "l.nightly_price ASC, l.created_at DESC"
	case "price_desc":
		orderBy = "l.nightly_price DESC, l.created_at DESC"
	case "rating":
		orderBy = "l.rating DESC, l.review_count DESC, l.created_at DESC"
	case "distance":
		orderBy = distanceExpr + " ASC, l.created_at DESC"
	}

	args = append(args, filter.Limit, filter.Offset)
	query := fmt.Sprintf(`
		SELECT %s
		  FROM estay.listings l
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE %s
		 ORDER BY %s
		 LIMIT $%d OFFSET $%d`,
		listingColumns, strings.Join(where, " AND "), orderBy, len(args)-1, len(args))

	listings, err := s.queryListings(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	if err := s.hydrateListings(ctx, listings); err != nil {
		return nil, err
	}
	if hasLatitude {
		for i := range listings {
			listings[i].DistanceKm = haversineKm(
				filter.Latitude, filter.Longitude,
				listings[i].Latitude, listings[i].Longitude)
		}
	}
	return listings, nil
}

func optionalStayRange(checkInRaw, checkOutRaw string) (time.Time, time.Time, int, error) {
	if strings.TrimSpace(checkInRaw) == "" && strings.TrimSpace(checkOutRaw) == "" {
		return time.Time{}, time.Time{}, 0, nil
	}
	if strings.TrimSpace(checkInRaw) == "" || strings.TrimSpace(checkOutRaw) == "" {
		return time.Time{}, time.Time{}, 0, invalid("check_in and check_out must be supplied together")
	}
	return parseStayRange(checkInRaw, checkOutRaw)
}

func (s *Service) GetListing(ctx context.Context, listingID string) (Listing, error) {
	listingID = strings.TrimSpace(listingID)
	if listingID == "" {
		return Listing{}, invalid("listing_id is required")
	}
	listing, err := s.queryListing(ctx, fmt.Sprintf(`
		SELECT %s
		  FROM estay.listings l
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE l.id = $1 AND l.status = 'published'`, listingColumns), listingID)
	if err != nil {
		return Listing{}, err
	}
	hydrated := []Listing{listing}
	if err := s.hydrateListings(ctx, hydrated); err != nil {
		return Listing{}, err
	}
	return hydrated[0], nil
}

func (s *Service) GetHostListing(ctx context.Context, userID, listingID string) (Listing, error) {
	listing, err := s.queryListing(ctx, fmt.Sprintf(`
		SELECT %s
		  FROM estay.listings l
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE l.id = $1 AND h.user_id = $2`, listingColumns), strings.TrimSpace(listingID), strings.TrimSpace(userID))
	if err == sql.ErrNoRows {
		return Listing{}, ErrNotFound
	}
	if err != nil {
		return Listing{}, err
	}
	hydrated := []Listing{listing}
	if err := s.hydrateListings(ctx, hydrated); err != nil {
		return Listing{}, err
	}
	return hydrated[0], nil
}

func (s *Service) ListHostListings(ctx context.Context, userID, status string, limit, offset int) ([]Listing, error) {
	hostID, err := s.ensureHost(ctx, strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && !validListingStatus(status) {
		return nil, invalid("unknown listing status")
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
	args := []any{hostID}
	where := "l.host_id = $1"
	if status != "" {
		args = append(args, status)
		where += " AND l.status = $2"
	}
	args = append(args, limit, offset)
	query := fmt.Sprintf(`
		SELECT %s
		  FROM estay.listings l
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE %s
		 ORDER BY l.created_at DESC
		 LIMIT $%d OFFSET $%d`, listingColumns, where, len(args)-1, len(args))
	listings, err := s.queryListings(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	if err := s.hydrateListings(ctx, listings); err != nil {
		return nil, err
	}
	return listings, nil
}

func (s *Service) CreateListing(ctx context.Context, userID string, input ListingInput) (Listing, error) {
	input, err := input.Normalize()
	if err != nil {
		return Listing{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()

	hostID, err := s.ensureHostTx(ctx, tx, strings.TrimSpace(userID))
	if err != nil {
		return Listing{}, err
	}
	var listingID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO estay.listings (
			host_id, title, summary, description, property_type,
			address_line1, address_line2, city, region, country, postal_code,
			latitude, longitude, max_guests, bedrooms, beds, bathrooms,
			nightly_price, cleaning_fee, currency, min_nights, max_nights,
			instant_book, status
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,
			$18,$19,'KES',$20,$21,$22,'draft'
		) RETURNING id::text`,
		hostID, input.Title, input.Summary, input.Description, input.PropertyType,
		input.AddressLine1, input.AddressLine2, input.City, input.Region, input.Country, input.PostalCode,
		input.Latitude, input.Longitude, input.MaxGuests, input.Bedrooms, input.Beds, input.Bathrooms,
		input.NightlyPrice, input.CleaningFee, input.MinNights, input.MaxNights, input.InstantBook).
		Scan(&listingID)
	if err != nil {
		return Listing{}, err
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	return s.GetHostListing(ctx, userID, listingID)
}

func (s *Service) UpdateListing(ctx context.Context, userID, listingID string, input ListingInput) (Listing, error) {
	input, err := input.Normalize()
	if err != nil {
		return Listing{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()

	hostID, err := s.requireListingOwnerTx(ctx, tx, userID, listingID)
	if err != nil {
		return Listing{}, err
	}
	var status string
	var photoCount int
	if err := tx.QueryRowContext(ctx, `SELECT status FROM estay.listings WHERE id = $1`, listingID).Scan(&status); err != nil {
		return Listing{}, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM estay.listing_photos WHERE listing_id = $1`, listingID).Scan(&photoCount); err != nil {
		return Listing{}, err
	}
	if status == ListingStatusPublished {
		if err := input.ReadyToPublish(photoCount); err != nil {
			return Listing{}, err
		}
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE estay.listings SET
			title = $3, summary = $4, description = $5, property_type = $6,
			address_line1 = $7, address_line2 = $8, city = $9, region = $10,
			country = $11, postal_code = $12, latitude = $13, longitude = $14,
			max_guests = $15, bedrooms = $16, beds = $17, bathrooms = $18,
			nightly_price = $19, cleaning_fee = $20, min_nights = $21,
			max_nights = $22, instant_book = $23
		 WHERE id = $1 AND host_id = $2`,
		listingID, hostID, input.Title, input.Summary, input.Description, input.PropertyType,
		input.AddressLine1, input.AddressLine2, input.City, input.Region, input.Country,
		input.PostalCode, input.Latitude, input.Longitude, input.MaxGuests, input.Bedrooms,
		input.Beds, input.Bathrooms, input.NightlyPrice, input.CleaningFee,
		input.MinNights, input.MaxNights, input.InstantBook)
	if err != nil {
		return Listing{}, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return Listing{}, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	return s.GetHostListing(ctx, userID, listingID)
}

func (s *Service) SetListingStatus(ctx context.Context, userID, listingID, status string) (Listing, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if !validListingStatus(status) {
		return Listing{}, invalid("unknown listing status")
	}
	current, err := s.GetHostListing(ctx, userID, listingID)
	if err != nil {
		return Listing{}, err
	}
	if status == ListingStatusPublished {
		if err := listingInputFrom(current).ReadyToPublish(len(current.Photos)); err != nil {
			return Listing{}, err
		}
		if err := s.requirePublishAccess(ctx, userID); err != nil {
			return Listing{}, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	hostID, err := s.requireListingOwnerTx(ctx, tx, userID, listingID)
	if err != nil {
		return Listing{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE estay.listings
		   SET status = $3,
		       published_at = CASE WHEN $3 = 'published' THEN COALESCE(published_at, CURRENT_TIMESTAMP) ELSE published_at END
		 WHERE id = $1 AND host_id = $2`, listingID, hostID, status); err != nil {
		return Listing{}, err
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	return s.GetHostListing(ctx, userID, listingID)
}

func (s *Service) SetListingAmenities(ctx context.Context, userID, listingID string, keys []string) (Listing, error) {
	keys = uniqueStrings(keys)
	for _, key := range keys {
		if strings.TrimSpace(key) == "" {
			return Listing{}, invalid("amenity keys cannot be empty")
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	if _, err := s.requireListingOwnerTx(ctx, tx, userID, listingID); err != nil {
		return Listing{}, err
	}
	if len(keys) > 0 {
		var found int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM estay.amenities WHERE key = ANY($1)`, pq.Array(keys)).Scan(&found); err != nil {
			return Listing{}, err
		}
		if found != len(keys) {
			return Listing{}, invalid("one or more amenity keys are unknown")
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM estay.listing_amenities WHERE listing_id = $1`, listingID); err != nil {
		return Listing{}, err
	}
	for _, key := range keys {
		if _, err := tx.ExecContext(ctx, `INSERT INTO estay.listing_amenities (listing_id, amenity_key) VALUES ($1, $2)`, listingID, key); err != nil {
			return Listing{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	return s.GetHostListing(ctx, userID, listingID)
}

func (s *Service) AddListingPhoto(ctx context.Context, userID, listingID, photoURL, caption string, isCover bool) (Listing, error) {
	photoURL, err := normalizePhotoURL(photoURL)
	if err != nil {
		return Listing{}, err
	}
	caption = strings.TrimSpace(caption)
	if len(caption) > 200 {
		return Listing{}, invalid("photo caption must be at most 200 characters")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	if _, err := s.requireListingOwnerTx(ctx, tx, userID, listingID); err != nil {
		return Listing{}, err
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM estay.listing_photos WHERE listing_id = $1`, listingID).Scan(&count); err != nil {
		return Listing{}, err
	}
	if count >= 30 {
		return Listing{}, invalid("a listing can have at most 30 photos")
	}
	if isCover || count == 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE estay.listing_photos SET is_cover = FALSE WHERE listing_id = $1`, listingID); err != nil {
			return Listing{}, err
		}
		isCover = true
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO estay.listing_photos (listing_id, url, caption, sort_order, is_cover)
		VALUES ($1, $2, $3, COALESCE((SELECT MAX(sort_order) + 10 FROM estay.listing_photos WHERE listing_id = $1), 10), $4)`,
		listingID, photoURL, caption, isCover)
	if err != nil {
		return Listing{}, err
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	return s.GetHostListing(ctx, userID, listingID)
}

func (s *Service) DeleteListingPhoto(ctx context.Context, userID, listingID, photoID string) (Listing, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	if _, err := s.requireListingOwnerTx(ctx, tx, userID, listingID); err != nil {
		return Listing{}, err
	}
	var wasCover bool
	err = tx.QueryRowContext(ctx, `DELETE FROM estay.listing_photos WHERE id = $1 AND listing_id = $2 RETURNING is_cover`, photoID, listingID).Scan(&wasCover)
	if err == sql.ErrNoRows {
		return Listing{}, ErrNotFound
	}
	if err != nil {
		return Listing{}, err
	}
	if wasCover {
		if _, err := tx.ExecContext(ctx, `
			UPDATE estay.listing_photos SET is_cover = TRUE
			 WHERE id = (SELECT id FROM estay.listing_photos WHERE listing_id = $1 ORDER BY sort_order, created_at LIMIT 1)`, listingID); err != nil {
			return Listing{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	return s.GetHostListing(ctx, userID, listingID)
}

func (s *Service) SetCoverPhoto(ctx context.Context, userID, listingID, photoID string) (Listing, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	if _, err := s.requireListingOwnerTx(ctx, tx, userID, listingID); err != nil {
		return Listing{}, err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM estay.listing_photos WHERE id = $1 AND listing_id = $2)`, photoID, listingID).Scan(&exists); err != nil {
		return Listing{}, err
	}
	if !exists {
		return Listing{}, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE estay.listing_photos SET is_cover = FALSE WHERE listing_id = $1`, listingID); err != nil {
		return Listing{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE estay.listing_photos SET is_cover = TRUE WHERE id = $1 AND listing_id = $2`, photoID, listingID); err != nil {
		return Listing{}, err
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	return s.GetHostListing(ctx, userID, listingID)
}

func (s *Service) requireListingOwnerTx(ctx context.Context, tx *sql.Tx, userID, listingID string) (string, error) {
	var hostID string
	err := tx.QueryRowContext(ctx, `
		SELECT l.host_id::text
		  FROM estay.listings l
		  JOIN estay.hosts h ON h.id = l.host_id
		 WHERE l.id = $1 AND h.user_id = $2
		 FOR UPDATE OF l`, strings.TrimSpace(listingID), strings.TrimSpace(userID)).Scan(&hostID)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	return hostID, err
}

func (s *Service) queryListings(ctx context.Context, query string, args ...any) ([]Listing, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	listings := make([]Listing, 0)
	for rows.Next() {
		listing, err := scanListing(rows)
		if err != nil {
			return nil, err
		}
		listings = append(listings, listing)
	}
	return listings, rows.Err()
}

func (s *Service) queryListing(ctx context.Context, query string, args ...any) (Listing, error) {
	return scanListing(s.db.QueryRowContext(ctx, query, args...))
}

func scanListing(scanner interface{ Scan(...any) error }) (Listing, error) {
	var listing Listing
	var publishedAt sql.NullTime
	err := scanner.Scan(
		&listing.ID, &listing.HostID, &listing.HostName, &listing.Title,
		&listing.Summary, &listing.Description, &listing.PropertyType,
		&listing.AddressLine1, &listing.AddressLine2, &listing.City,
		&listing.Region, &listing.Country, &listing.PostalCode,
		&listing.Latitude, &listing.Longitude, &listing.MaxGuests,
		&listing.Bedrooms, &listing.Beds, &listing.Bathrooms,
		&listing.NightlyPrice, &listing.CleaningFee, &listing.Currency,
		&listing.MinNights, &listing.MaxNights, &listing.InstantBook,
		&listing.Status, &listing.Rating, &listing.ReviewCount,
		&publishedAt, &listing.CreatedAt, &listing.UpdatedAt,
	)
	if err != nil {
		return Listing{}, err
	}
	if publishedAt.Valid {
		value := publishedAt.Time
		listing.PublishedAt = &value
	}
	listing.Amenities = []Amenity{}
	listing.Photos = []Photo{}
	return listing, nil
}

// hydrateListings loads photos and amenities in two batched queries rather than
// two per listing.
func (s *Service) hydrateListings(ctx context.Context, listings []Listing) error {
	if len(listings) == 0 {
		return nil
	}
	ids := make([]string, 0, len(listings))
	index := make(map[string]int, len(listings))
	for i := range listings {
		ids = append(ids, listings[i].ID)
		index[listings[i].ID] = i
	}
	photoRows, err := s.db.QueryContext(ctx, `
		SELECT id::text, listing_id::text, url, caption, sort_order, is_cover
		  FROM estay.listing_photos
		 WHERE listing_id = ANY($1)
		 ORDER BY is_cover DESC, sort_order, created_at`, pq.Array(ids))
	if err != nil {
		return err
	}
	for photoRows.Next() {
		var photo Photo
		var listingID string
		if err := photoRows.Scan(&photo.ID, &listingID, &photo.URL, &photo.Caption, &photo.SortOrder, &photo.IsCover); err != nil {
			photoRows.Close()
			return err
		}
		if i, ok := index[listingID]; ok {
			listings[i].Photos = append(listings[i].Photos, photo)
		}
	}
	if err := photoRows.Close(); err != nil {
		return err
	}
	if err := photoRows.Err(); err != nil {
		return err
	}

	amenityRows, err := s.db.QueryContext(ctx, `
		SELECT la.listing_id::text, a.key, a.label, a.category
		  FROM estay.listing_amenities la
		  JOIN estay.amenities a ON a.key = la.amenity_key
		 WHERE la.listing_id = ANY($1)
		 ORDER BY a.sort_order, a.key`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer amenityRows.Close()
	for amenityRows.Next() {
		var listingID string
		var amenity Amenity
		if err := amenityRows.Scan(&listingID, &amenity.Key, &amenity.Label, &amenity.Category); err != nil {
			return err
		}
		if i, ok := index[listingID]; ok {
			listings[i].Amenities = append(listings[i].Amenities, amenity)
		}
	}
	return amenityRows.Err()
}

func listingInputFrom(listing Listing) ListingInput {
	return ListingInput{
		Title: listing.Title, Summary: listing.Summary, Description: listing.Description,
		PropertyType: listing.PropertyType, AddressLine1: listing.AddressLine1,
		AddressLine2: listing.AddressLine2, City: listing.City, Region: listing.Region,
		Country: listing.Country, PostalCode: listing.PostalCode,
		Latitude: listing.Latitude, Longitude: listing.Longitude,
		MaxGuests: listing.MaxGuests, Bedrooms: listing.Bedrooms, Beds: listing.Beds,
		Bathrooms: listing.Bathrooms, NightlyPrice: listing.NightlyPrice,
		CleaningFee: listing.CleaningFee, MinNights: listing.MinNights,
		MaxNights: listing.MaxNights, InstantBook: listing.InstantBook,
	}
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
