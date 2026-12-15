package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

type rowScanner interface {
	Scan(dest ...any) error
}

const activeSeatClaim = `EXISTS (
	SELECT 1
	  FROM travel.booking_seats bs
	  JOIN travel.bookings b ON b.id = bs.booking_id
	 WHERE bs.trip_id = s.trip_id
	   AND bs.seat_code = s.seat_code
	   AND bs.released_at IS NULL
	   AND (b.status = 'confirmed'
	        OR (b.status = 'pending' AND b.expires_at > CURRENT_TIMESTAMP))
)`

const tripColumns = `
	t.id::text, t.mode, t.provider_id, t.provider_name, t.origin, t.destination,
	t.departure_at, t.arrival_at, t.vehicle_name, t.currency, t.status,
	(SELECT count(*)::int
	   FROM travel.trip_seats s
	  WHERE s.trip_id = t.id
	    AND NOT ` + activeSeatClaim + `),
	COALESCE((SELECT min(s.price)::float8
	   FROM travel.trip_seats s
	  WHERE s.trip_id = t.id
	    AND NOT ` + activeSeatClaim + `), 0)`

func scanTrip(row rowScanner) (Trip, error) {
	var trip Trip
	err := row.Scan(
		&trip.ID, &trip.Mode, &trip.ProviderID, &trip.ProviderName,
		&trip.Origin, &trip.Destination, &trip.DepartureAt, &trip.ArrivalAt,
		&trip.VehicleName, &trip.Currency, &trip.Status,
		&trip.AvailableSeats, &trip.LowestFare,
	)
	return trip, err
}

func (s *Service) ListTrips(ctx context.Context, filter TripFilter) ([]Trip, error) {
	now := s.now().UTC()
	filter, err := filter.Normalize(now)
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT `+tripColumns+`
		  FROM travel.trips t
		 WHERE t.mode = $1
		   AND lower(t.origin) = lower($2)
		   AND lower(t.destination) = lower($3)
		   AND t.departure_at >= ($4::date::timestamp AT TIME ZONE 'UTC')
		   AND t.departure_at < (($4::date + INTERVAL '1 day') AT TIME ZONE 'UTC')
		   AND t.departure_at > $5
		   AND t.status = 'scheduled'
		   AND (SELECT count(*)::int
		          FROM travel.trip_seats s
		         WHERE s.trip_id = t.id
		           AND ($6 = '' OR s.fare_tier_key = $6)
		           AND NOT `+activeSeatClaim+`) >= $7
		 ORDER BY t.departure_at, t.provider_name
		 LIMIT $8 OFFSET $9`,
		filter.Mode, filter.Origin, filter.Destination, filter.DepartureDate, now,
		filter.FareTierKey, filter.PassengerCount, filter.Limit, filter.Offset)
	if err != nil {
		return nil, err
	}

	trips := make([]Trip, 0)
	for rows.Next() {
		trip, scanErr := scanTrip(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		trips = append(trips, trip)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	for i := range trips {
		trips[i].FareTiers, err = s.listFareTiers(ctx, trips[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return trips, nil
}

func (s *Service) listFareTiers(ctx context.Context, tripID string) ([]FareTier, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.fare_tier_key, s.fare_tier_name, min(s.price)::float8,
		       count(*)::int, t.currency
		  FROM travel.trip_seats s
		  JOIN travel.trips t ON t.id = s.trip_id
		 WHERE s.trip_id::text = $1
		   AND NOT `+activeSeatClaim+`
		 GROUP BY s.fare_tier_key, s.fare_tier_name, t.currency
		 ORDER BY min(s.price), s.fare_tier_name`, tripID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tiers := make([]FareTier, 0)
	for rows.Next() {
		var tier FareTier
		if err := rows.Scan(&tier.Key, &tier.Name, &tier.FromPrice, &tier.AvailableSeats, &tier.Currency); err != nil {
			return nil, err
		}
		tiers = append(tiers, tier)
	}
	return tiers, rows.Err()
}

func (s *Service) GetTrip(ctx context.Context, tripID string) (Trip, error) {
	tripID = strings.TrimSpace(tripID)
	if tripID == "" {
		return Trip{}, invalid("trip_id is required")
	}
	trip, err := scanTrip(s.db.QueryRowContext(ctx, `
		SELECT `+tripColumns+`
		  FROM travel.trips t
		 WHERE t.id::text = $1`, tripID))
	if errors.Is(err, sql.ErrNoRows) {
		return Trip{}, ErrNotFound
	}
	if err != nil {
		return Trip{}, err
	}
	trip.FareTiers, err = s.listFareTiers(ctx, trip.ID)
	if err != nil {
		return Trip{}, err
	}
	return trip, nil
}

func (s *Service) GetTripSeats(ctx context.Context, tripID string) (Trip, []Seat, error) {
	trip, err := s.GetTrip(ctx, tripID)
	if err != nil {
		return Trip{}, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.seat_code, s.row_label, s.seat_number, s.column_number,
		       s.seat_type, s.fare_tier_key, s.fare_tier_name,
		       s.price::float8, t.currency,
		       s.is_window,
		       CASE
		         WHEN b.status = 'confirmed' THEN 'booked'
		         WHEN b.status = 'pending' THEN 'held'
		         ELSE 'available'
		       END
		  FROM travel.trip_seats s
		  JOIN travel.trips t ON t.id = s.trip_id
		  LEFT JOIN travel.booking_seats bs
		    ON bs.trip_id = s.trip_id
		   AND bs.seat_code = s.seat_code
		   AND bs.released_at IS NULL
		  LEFT JOIN travel.bookings b
		    ON b.id = bs.booking_id
		   AND (b.status = 'confirmed'
		        OR (b.status = 'pending' AND b.expires_at > CURRENT_TIMESTAMP))
		 WHERE s.trip_id::text = $1
		 ORDER BY s.row_label, s.column_number, s.seat_number`, trip.ID)
	if err != nil {
		return Trip{}, nil, err
	}
	defer rows.Close()

	seats := make([]Seat, 0)
	for rows.Next() {
		var seat Seat
		if err := rows.Scan(
			&seat.Code, &seat.RowLabel, &seat.Number, &seat.Column,
			&seat.SeatType, &seat.FareTierKey, &seat.FareTierName,
			&seat.Price, &seat.Currency, &seat.IsWindow, &seat.Status,
		); err != nil {
			return Trip{}, nil, err
		}
		seats = append(seats, seat)
	}
	if err := rows.Err(); err != nil {
		return Trip{}, nil, err
	}
	return trip, seats, nil
}

func (s *Service) CreateTrip(ctx context.Context, raw TripInput) (Trip, error) {
	input, err := raw.Normalize(s.now())
	if err != nil {
		return Trip{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Trip{}, err
	}
	defer tx.Rollback()

	var tripID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO travel.trips (
			mode, provider_id, provider_name, origin, destination,
			departure_at, arrival_at, vehicle_name, currency
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id::text`,
		input.Mode, input.ProviderID, input.ProviderName, input.Origin,
		input.Destination, input.DepartureAt, input.ArrivalAt,
		input.VehicleName, input.Currency).Scan(&tripID)
	if err != nil {
		return Trip{}, err
	}
	for _, seat := range input.Seats {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO travel.trip_seats (
				trip_id, seat_code, row_label, seat_number, column_number,
				seat_type, fare_tier_key, fare_tier_name, price, is_window
			) VALUES ($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			tripID, seat.Code, seat.RowLabel, seat.Number, seat.Column,
			seat.SeatType, seat.FareTierKey, seat.FareTierName,
			seat.Price, seat.IsWindow); err != nil {
			return Trip{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Trip{}, err
	}
	return s.GetTrip(ctx, tripID)
}
