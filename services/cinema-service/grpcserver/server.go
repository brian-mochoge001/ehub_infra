// Package grpcserver exposes cinema-service over gRPC. The HTTP handlers and the
// gateway both delegate to the same service layer.
package grpcserver

import (
	"context"
	"errors"
	"time"

	"ehub/cinema/services"
	"ehub/platform/auth"
	cinemapb "ehub/proto/cinema"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	cinemapb.UnimplementedCinemaServiceServer
	service *services.Service
}

func New(service *services.Service) *Server {
	return &Server{service: service}
}

func caller(ctx context.Context) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok || userID == "" {
		return "", status.Error(codes.Unauthenticated, "valid session required")
	}
	return userID, nil
}

func requireAdmin(ctx context.Context) error {
	if !auth.HasRole(ctx, "admin") && !auth.HasRole(ctx, "executive_admin") {
		return status.Error(codes.PermissionDenied, "admin role required")
	}
	return nil
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, services.ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, services.ErrConflict):
		return status.Error(codes.Aborted, err.Error())
	case errors.Is(err, services.ErrInsufficientFunds), errors.Is(err, services.ErrPaymentRejected):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, services.ErrPaymentUnavailable):
		return status.Error(codes.Unavailable, err.Error())
	default:
		return status.Error(codes.Internal, "cinema request failed")
	}
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func toInt32s(values []int) []int32 {
	out := make([]int32, len(values))
	for i, value := range values {
		out[i] = int32(value)
	}
	return out
}

func int32sToInts(values []int32) []int {
	out := make([]int, len(values))
	for i, value := range values {
		out[i] = int(value)
	}
	return out
}

func toMovie(movie services.Movie) *cinemapb.Movie {
	return &cinemapb.Movie{
		Id: movie.ID, Title: movie.Title, Synopsis: movie.Synopsis,
		Genre: movie.Genre, AgeRating: movie.AgeRating,
		DurationMinutes: int32(movie.DurationMinutes),
		PosterUrl:       movie.PosterURL, TrailerUrl: movie.TrailerURL,
		ReleaseDate: movie.ReleaseDate, Status: movie.Status,
		CreatedAt: formatTime(movie.CreatedAt), UpdatedAt: formatTime(movie.UpdatedAt),
	}
}

func toCinema(cinema services.Cinema) *cinemapb.Cinema {
	return &cinemapb.Cinema{
		Id: cinema.ID, Name: cinema.Name, Address: cinema.Address,
		City: cinema.City, Latitude: cinema.Latitude, Longitude: cinema.Longitude,
		Phone: cinema.Phone, CreatedAt: formatTime(cinema.CreatedAt),
		UpdatedAt: formatTime(cinema.UpdatedAt),
	}
}

func toShowtime(showtime services.Showtime) *cinemapb.Showtime {
	return &cinemapb.Showtime{
		Id: showtime.ID, MovieId: showtime.MovieID,
		MovieTitle: showtime.MovieTitle, MoviePosterUrl: showtime.MoviePosterURL,
		MovieDurationMinutes: int32(showtime.MovieDurationMinutes),
		CinemaId:             showtime.CinemaID, CinemaName: showtime.CinemaName,
		CinemaAddress: showtime.CinemaAddress, City: showtime.City,
		Latitude: showtime.Latitude, Longitude: showtime.Longitude,
		HallName: showtime.HallName, StartsAt: formatTime(showtime.StartsAt),
		PriceKes: showtime.PriceKES, Currency: showtime.Currency,
		SeatRows: int32(showtime.SeatRows), SeatsPerRow: int32(showtime.SeatsPerRow),
		TotalSeats: int32(showtime.TotalSeats), AvailableSeats: int32(showtime.AvailableSeats),
		Status: showtime.Status, RowSeatCounts: toInt32s(showtime.RowSeatCounts),
	}
}

func toBooking(booking services.Booking) *cinemapb.Booking {
	seats := make([]*cinemapb.BookingSeat, 0, len(booking.Seats))
	for _, seat := range booking.Seats {
		seats = append(seats, &cinemapb.BookingSeat{Code: seat.Code, PriceKes: seat.PriceKES})
	}
	return &cinemapb.Booking{
		Id: booking.ID, UserId: booking.UserID, ShowtimeId: booking.ShowtimeID,
		MovieTitle: booking.MovieTitle, CinemaName: booking.CinemaName,
		HallName: booking.HallName, StartsAt: formatTime(booking.StartsAt),
		TotalKes: booking.TotalKES, Currency: booking.Currency,
		Status: booking.Status, ExpiresAt: formatTime(booking.ExpiresAt),
		PaymentStatus:        booking.PaymentStatus,
		PaymentTransactionId: booking.PaymentTransactionID,
		PaidAt:               formatOptionalTime(booking.PaidAt),
		Seats:                seats, GuestNote: booking.GuestNote,
		CreatedAt: formatTime(booking.CreatedAt), UpdatedAt: formatTime(booking.UpdatedAt),
	}
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return formatTime(*value)
}

func (s *Server) ListMovies(ctx context.Context, req *cinemapb.ListMoviesRequest) (*cinemapb.ListMoviesResponse, error) {
	movies, err := s.service.ListMovies(ctx, services.MovieFilter{
		Status: req.GetStatus(), Query: req.GetQuery(),
		Limit: int(req.GetLimit()), Offset: int(req.GetOffset()),
	})
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*cinemapb.Movie, 0, len(movies))
	for _, movie := range movies {
		out = append(out, toMovie(movie))
	}
	return &cinemapb.ListMoviesResponse{Movies: out}, nil
}

func (s *Server) GetMovie(ctx context.Context, req *cinemapb.GetMovieRequest) (*cinemapb.GetMovieResponse, error) {
	movie, err := s.service.GetMovie(ctx, req.GetMovieId())
	if err != nil {
		return nil, mapError(err)
	}
	return &cinemapb.GetMovieResponse{Movie: toMovie(movie)}, nil
}

func (s *Server) ListCinemas(ctx context.Context, req *cinemapb.ListCinemasRequest) (*cinemapb.ListCinemasResponse, error) {
	cinemas, err := s.service.ListCinemas(ctx, services.CinemaFilter{
		City: req.GetCity(), Query: req.GetQuery(),
		Limit: int(req.GetLimit()), Offset: int(req.GetOffset()),
	})
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*cinemapb.Cinema, 0, len(cinemas))
	for _, cinema := range cinemas {
		out = append(out, toCinema(cinema))
	}
	return &cinemapb.ListCinemasResponse{Cinemas: out}, nil
}

func (s *Server) ListShowtimes(ctx context.Context, req *cinemapb.ListShowtimesRequest) (*cinemapb.ListShowtimesResponse, error) {
	showtimes, err := s.service.ListShowtimes(ctx, services.ShowtimeFilter{
		MovieID: req.GetMovieId(), CinemaID: req.GetCinemaId(), City: req.GetCity(),
		From: req.GetFrom(), To: req.GetTo(),
		Limit: int(req.GetLimit()), Offset: int(req.GetOffset()),
	})
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*cinemapb.Showtime, 0, len(showtimes))
	for _, showtime := range showtimes {
		out = append(out, toShowtime(showtime))
	}
	return &cinemapb.ListShowtimesResponse{Showtimes: out}, nil
}

func (s *Server) GetShowtimeSeats(ctx context.Context, req *cinemapb.GetShowtimeSeatsRequest) (*cinemapb.GetShowtimeSeatsResponse, error) {
	showtime, seats, err := s.service.GetShowtimeSeats(ctx, req.GetShowtimeId())
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*cinemapb.Seat, 0, len(seats))
	for _, seat := range seats {
		out = append(out, &cinemapb.Seat{
			Code: seat.Code, RowLabel: seat.RowLabel,
			Number: int32(seat.Number), Status: seat.Status,
		})
	}
	return &cinemapb.GetShowtimeSeatsResponse{Showtime: toShowtime(showtime), Seats: out}, nil
}

func (s *Server) CreateBooking(ctx context.Context, req *cinemapb.CreateBookingRequest) (*cinemapb.CreateBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.CreateBooking(
		ctx, userID, req.GetShowtimeId(), req.GetSeatCodes(), req.GetGuestNote())
	if err != nil {
		return nil, mapError(err)
	}
	return &cinemapb.CreateBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) GetBooking(ctx context.Context, req *cinemapb.GetBookingRequest) (*cinemapb.GetBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.GetBooking(ctx, userID, req.GetBookingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &cinemapb.GetBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) ListMyBookings(ctx context.Context, req *cinemapb.ListMyBookingsRequest) (*cinemapb.ListMyBookingsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	bookings, err := s.service.ListMyBookings(
		ctx, userID, req.GetStatus(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*cinemapb.Booking, 0, len(bookings))
	for _, booking := range bookings {
		out = append(out, toBooking(booking))
	}
	return &cinemapb.ListMyBookingsResponse{Bookings: out}, nil
}

func (s *Server) CancelBooking(ctx context.Context, req *cinemapb.CancelBookingRequest) (*cinemapb.CancelBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.CancelBooking(ctx, userID, req.GetBookingId(), req.GetReason())
	if err != nil {
		return nil, mapError(err)
	}
	return &cinemapb.CancelBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) PayBooking(ctx context.Context, req *cinemapb.PayBookingRequest) (*cinemapb.PayBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.PayBooking(ctx, userID, req.GetBookingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &cinemapb.PayBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) CreateMovie(ctx context.Context, req *cinemapb.CreateMovieRequest) (*cinemapb.CreateMovieResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	movie, err := s.service.CreateMovie(ctx, services.MovieInput{
		Title: req.GetTitle(), Synopsis: req.GetSynopsis(), Genre: req.GetGenre(),
		AgeRating: req.GetAgeRating(), DurationMinutes: int(req.GetDurationMinutes()),
		PosterURL: req.GetPosterUrl(), TrailerURL: req.GetTrailerUrl(),
		ReleaseDate: req.GetReleaseDate(), Status: req.GetStatus(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &cinemapb.CreateMovieResponse{Movie: toMovie(movie)}, nil
}

func (s *Server) CreateCinema(ctx context.Context, req *cinemapb.CreateCinemaRequest) (*cinemapb.CreateCinemaResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	cinema, err := s.service.CreateCinema(ctx, services.CinemaInput{
		Name: req.GetName(), Address: req.GetAddress(), City: req.GetCity(),
		Latitude: req.GetLatitude(), Longitude: req.GetLongitude(), Phone: req.GetPhone(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &cinemapb.CreateCinemaResponse{Cinema: toCinema(cinema)}, nil
}

func (s *Server) CreateShowtime(ctx context.Context, req *cinemapb.CreateShowtimeRequest) (*cinemapb.CreateShowtimeResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	showtime, err := s.service.CreateShowtime(ctx, services.ShowtimeInput{
		MovieID: req.GetMovieId(), CinemaID: req.GetCinemaId(),
		HallName: req.GetHallName(), StartsAt: req.GetStartsAt(),
		PriceKES: req.GetPriceKes(), SeatRows: int(req.GetSeatRows()),
		SeatsPerRow: int(req.GetSeatsPerRow()), RowSeatCounts: int32sToInts(req.GetRowSeatCounts()),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &cinemapb.CreateShowtimeResponse{Showtime: toShowtime(showtime)}, nil
}
