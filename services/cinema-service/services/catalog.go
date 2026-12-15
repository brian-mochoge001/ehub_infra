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

type rowScanner interface {
	Scan(dest ...any) error
}

const movieColumns = `
	id::text,
	title,
	synopsis,
	genre,
	age_rating,
	duration_minutes,
	poster_url,
	trailer_url,
	COALESCE(to_char(release_date, 'YYYY-MM-DD'), ''),
	status,
	created_at,
	updated_at`

const cinemaColumns = `
	id::text,
	name,
	address,
	city,
	latitude::float8,
	longitude::float8,
	phone,
	created_at,
	updated_at`

const showtimeColumns = `
	t.id::text,
	t.movie_id::text,
	m.title,
	m.poster_url,
	m.duration_minutes,
	t.cinema_id::text,
	c.name,
	c.address,
	c.city,
	c.latitude::float8,
	c.longitude::float8,
	t.hall_name,
	t.starts_at,
	t.price_kes::float8,
	t.currency,
	t.seat_rows,
	t.seats_per_row,
	t.row_seat_counts,
	(SELECT COALESCE(SUM(seat_count), 0)::int
	   FROM unnest(t.row_seat_counts) AS counts(seat_count)),
	(SELECT COALESCE(SUM(seat_count), 0)::int
	   FROM unnest(t.row_seat_counts) AS counts(seat_count)) - COALESCE((
		SELECT count(*)::int
		  FROM cinema.booking_seats bs
		  JOIN cinema.bookings b ON b.id = bs.booking_id
		 WHERE bs.showtime_id = t.id
		   AND bs.released_at IS NULL
		   AND (b.status = 'confirmed'
		        OR (b.status = 'pending' AND b.expires_at > CURRENT_TIMESTAMP))
	), 0),
	t.status`

func scanMovie(row rowScanner) (Movie, error) {
	var movie Movie
	err := row.Scan(
		&movie.ID, &movie.Title, &movie.Synopsis, &movie.Genre, &movie.AgeRating,
		&movie.DurationMinutes, &movie.PosterURL, &movie.TrailerURL,
		&movie.ReleaseDate, &movie.Status, &movie.CreatedAt, &movie.UpdatedAt,
	)
	return movie, err
}

func scanCinema(row rowScanner) (Cinema, error) {
	var cinema Cinema
	err := row.Scan(
		&cinema.ID, &cinema.Name, &cinema.Address, &cinema.City,
		&cinema.Latitude, &cinema.Longitude, &cinema.Phone,
		&cinema.CreatedAt, &cinema.UpdatedAt,
	)
	return cinema, err
}

func scanShowtime(row rowScanner) (Showtime, error) {
	var showtime Showtime
	var rowSeatCounts pq.Int64Array
	err := row.Scan(
		&showtime.ID, &showtime.MovieID, &showtime.MovieTitle,
		&showtime.MoviePosterURL, &showtime.MovieDurationMinutes,
		&showtime.CinemaID, &showtime.CinemaName, &showtime.CinemaAddress,
		&showtime.City, &showtime.Latitude, &showtime.Longitude,
		&showtime.HallName, &showtime.StartsAt, &showtime.PriceKES,
		&showtime.Currency, &showtime.SeatRows, &showtime.SeatsPerRow, &rowSeatCounts,
		&showtime.TotalSeats, &showtime.AvailableSeats, &showtime.Status,
	)
	if err != nil {
		return Showtime{}, err
	}
	showtime.RowSeatCounts = make([]int, len(rowSeatCounts))
	for i, count := range rowSeatCounts {
		showtime.RowSeatCounts[i] = int(count)
	}
	return showtime, err
}

// ListMovies returns the public film catalogue. An empty status hides archived
// films; an explicit status filters to that state.
func (s *Service) ListMovies(ctx context.Context, filter MovieFilter) ([]Movie, error) {
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	if status != "" && !validMovieStatuses[status] {
		return nil, invalid("status must be now_playing, coming_soon or archived")
	}
	query := strings.TrimSpace(filter.Query)
	if len(query) > 100 {
		return nil, invalid("query is too long")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+movieColumns+`
		  FROM cinema.movies
		 WHERE ($1 = '' OR status = $1)
		   AND ($1 <> '' OR status <> 'archived')
		   AND ($2 = '' OR title ILIKE '%' || $2 || '%' OR genre ILIKE '%' || $2 || '%')
		 ORDER BY CASE status
		            WHEN 'now_playing' THEN 0
		            WHEN 'coming_soon' THEN 1
		            ELSE 2
		          END,
		          release_date DESC NULLS LAST,
		          title
		 LIMIT $3 OFFSET $4`,
		status, query, clampLimit(filter.Limit), clampOffset(filter.Offset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	movies := make([]Movie, 0)
	for rows.Next() {
		movie, err := scanMovie(rows)
		if err != nil {
			return nil, err
		}
		movies = append(movies, movie)
	}
	return movies, rows.Err()
}

func (s *Service) GetMovie(ctx context.Context, movieID string) (Movie, error) {
	movieID = strings.TrimSpace(movieID)
	if movieID == "" {
		return Movie{}, invalid("movie_id is required")
	}
	movie, err := scanMovie(s.db.QueryRowContext(ctx, `
		SELECT `+movieColumns+`
		  FROM cinema.movies
		 WHERE id::text = $1`, movieID))
	if errors.Is(err, sql.ErrNoRows) {
		return Movie{}, ErrNotFound
	}
	if err != nil {
		return Movie{}, err
	}
	return movie, nil
}

func (s *Service) ListCinemas(ctx context.Context, filter CinemaFilter) ([]Cinema, error) {
	city := strings.TrimSpace(filter.City)
	query := strings.TrimSpace(filter.Query)
	if len(city) > 100 || len(query) > 100 {
		return nil, invalid("cinema search text is too long")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+cinemaColumns+`
		  FROM cinema.cinemas
		 WHERE ($1 = '' OR city ILIKE '%' || $1 || '%')
		   AND ($2 = '' OR name ILIKE '%' || $2 || '%' OR address ILIKE '%' || $2 || '%')
		 ORDER BY city, name
		 LIMIT $3 OFFSET $4`,
		city, query, clampLimit(filter.Limit), clampOffset(filter.Offset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cinemas := make([]Cinema, 0)
	for rows.Next() {
		cinema, err := scanCinema(rows)
		if err != nil {
			return nil, err
		}
		cinemas = append(cinemas, cinema)
	}
	return cinemas, rows.Err()
}

// ListShowtimes returns scheduled screenings in a time window. The default
// window is now through fourteen days ahead, so the public catalogue never
// exposes past screenings unless a caller explicitly asks for them.
func (s *Service) ListShowtimes(ctx context.Context, filter ShowtimeFilter) ([]Showtime, error) {
	now := s.now().UTC()
	from, err := parseOptionalTime(filter.From, "from", now)
	if err != nil {
		return nil, err
	}
	to, err := parseOptionalTime(filter.To, "to", now.Add(14*24*time.Hour))
	if err != nil {
		return nil, err
	}
	if !to.After(from) {
		return nil, invalid("to must be after from")
	}
	movieID := strings.TrimSpace(filter.MovieID)
	cinemaID := strings.TrimSpace(filter.CinemaID)
	city := strings.TrimSpace(filter.City)
	if len(movieID) > 100 || len(cinemaID) > 100 || len(city) > 100 {
		return nil, invalid("showtime filter is too long")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+showtimeColumns+`
		  FROM cinema.showtimes t
		  JOIN cinema.movies m ON m.id = t.movie_id
		  JOIN cinema.cinemas c ON c.id = t.cinema_id
		 WHERE t.status = 'scheduled'
		   AND t.starts_at >= $1
		   AND t.starts_at < $2
		   AND ($3 = '' OR t.movie_id::text = $3)
		   AND ($4 = '' OR t.cinema_id::text = $4)
		   AND ($5 = '' OR c.city ILIKE '%' || $5 || '%')
		 ORDER BY t.starts_at, m.title
		 LIMIT $6 OFFSET $7`,
		from, to, movieID, cinemaID, city, clampLimit(filter.Limit), clampOffset(filter.Offset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	showtimes := make([]Showtime, 0)
	for rows.Next() {
		showtime, err := scanShowtime(rows)
		if err != nil {
			return nil, err
		}
		showtimes = append(showtimes, showtime)
	}
	return showtimes, rows.Err()
}

func (s *Service) getShowtime(ctx context.Context, showtimeID string, onlyScheduled bool) (Showtime, error) {
	showtimeID = strings.TrimSpace(showtimeID)
	if showtimeID == "" {
		return Showtime{}, invalid("showtime_id is required")
	}
	query := `SELECT ` + showtimeColumns + `
		  FROM cinema.showtimes t
		  JOIN cinema.movies m ON m.id = t.movie_id
		  JOIN cinema.cinemas c ON c.id = t.cinema_id
		 WHERE t.id::text = $1`
	if onlyScheduled {
		query += ` AND t.status = 'scheduled'`
	}
	showtime, err := scanShowtime(s.db.QueryRowContext(ctx, query, showtimeID))
	if errors.Is(err, sql.ErrNoRows) {
		return Showtime{}, ErrNotFound
	}
	if err != nil {
		return Showtime{}, err
	}
	return showtime, nil
}

// GetShowtimeSeats returns the complete seat layout with live status. A
// pending hold appears as `held`; it becomes available again when it expires.
func (s *Service) GetShowtimeSeats(ctx context.Context, showtimeID string) (Showtime, []Seat, error) {
	showtime, err := s.getShowtime(ctx, showtimeID, true)
	if err != nil {
		return Showtime{}, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT bs.seat_code, b.status
		  FROM cinema.booking_seats bs
		  JOIN cinema.bookings b ON b.id = bs.booking_id
		 WHERE bs.showtime_id = $1::uuid
		   AND bs.released_at IS NULL
		   AND (b.status = 'confirmed'
		        OR (b.status = 'pending' AND b.expires_at > CURRENT_TIMESTAMP))`,
		showtime.ID)
	if err != nil {
		return Showtime{}, nil, err
	}
	defer rows.Close()

	occupied := make(map[string]string)
	for rows.Next() {
		var code, bookingStatus string
		if err := rows.Scan(&code, &bookingStatus); err != nil {
			return Showtime{}, nil, err
		}
		if bookingStatus == BookingStatusConfirmed {
			occupied[code] = SeatStatusBooked
		} else {
			occupied[code] = SeatStatusHeld
		}
	}
	if err := rows.Err(); err != nil {
		return Showtime{}, nil, err
	}

	seats := generateSeats(showtime.RowSeatCounts, occupied)
	showtime.AvailableSeats = 0
	for _, seat := range seats {
		if seat.Status == SeatStatusAvailable {
			showtime.AvailableSeats++
		}
	}
	return showtime, seats, nil
}

func (s *Service) CreateMovie(ctx context.Context, input MovieInput) (Movie, error) {
	input, err := input.Normalize()
	if err != nil {
		return Movie{}, err
	}
	var movieID string
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO cinema.movies (
			title, synopsis, genre, age_rating, duration_minutes,
			poster_url, trailer_url, release_date, status
		) VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8, '')::date,$9)
		RETURNING id::text`,
		input.Title, input.Synopsis, input.Genre, input.AgeRating,
		input.DurationMinutes, input.PosterURL, input.TrailerURL,
		input.ReleaseDate, input.Status).Scan(&movieID)
	if err != nil {
		return Movie{}, mapDBError(err)
	}
	return s.GetMovie(ctx, movieID)
}

func (s *Service) CreateCinema(ctx context.Context, input CinemaInput) (Cinema, error) {
	input, err := input.Normalize()
	if err != nil {
		return Cinema{}, err
	}
	var cinemaID string
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO cinema.cinemas (name, address, city, latitude, longitude, phone)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id::text`,
		input.Name, input.Address, input.City, input.Latitude, input.Longitude, input.Phone).
		Scan(&cinemaID)
	if err != nil {
		return Cinema{}, mapDBError(err)
	}
	cinema, err := scanCinema(s.db.QueryRowContext(ctx, `
		SELECT `+cinemaColumns+` FROM cinema.cinemas WHERE id::text = $1`, cinemaID))
	if err != nil {
		return Cinema{}, err
	}
	return cinema, nil
}

func (s *Service) CreateShowtime(ctx context.Context, input ShowtimeInput) (Showtime, error) {
	input, err := input.Normalize(s.now().UTC())
	if err != nil {
		return Showtime{}, err
	}
	var movieExists, cinemaExists bool
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM cinema.movies WHERE id::text = $1),
		       EXISTS (SELECT 1 FROM cinema.cinemas WHERE id::text = $2)`,
		input.MovieID, input.CinemaID).Scan(&movieExists, &cinemaExists); err != nil {
		return Showtime{}, err
	}
	if !movieExists {
		return Showtime{}, fmt.Errorf("%w: movie not found", ErrNotFound)
	}
	if !cinemaExists {
		return Showtime{}, fmt.Errorf("%w: cinema not found", ErrNotFound)
	}
	startsAt, _ := time.Parse(time.RFC3339, input.StartsAt)
	var showtimeID string
	rowSeatCounts := make([]int64, len(input.RowSeatCounts))
	for i, count := range input.RowSeatCounts {
		rowSeatCounts[i] = int64(count)
	}
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO cinema.showtimes (
			movie_id, cinema_id, hall_name, starts_at, price_kes,
			seat_rows, seats_per_row, row_seat_counts
		) VALUES ($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8)
		RETURNING id::text`,
		input.MovieID, input.CinemaID, input.HallName, startsAt,
		input.PriceKES, input.SeatRows, input.SeatsPerRow, pq.Array(rowSeatCounts)).Scan(&showtimeID)
	if err != nil {
		return Showtime{}, mapDBError(err)
	}
	return s.getShowtime(ctx, showtimeID, false)
}

func mapDBError(err error) error {
	if err == nil {
		return nil
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		switch pqErr.Code {
		case "23505":
			return fmt.Errorf("%w: that record already exists or the seat is already held", ErrConflict)
		case "23503":
			return fmt.Errorf("%w: a referenced record does not exist", ErrNotFound)
		case "23514", "22P02", "22007":
			return fmt.Errorf("%w: a value is outside the accepted range", ErrInvalidInput)
		}
	}
	return err
}
