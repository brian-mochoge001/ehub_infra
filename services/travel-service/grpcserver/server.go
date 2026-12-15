package grpcserver

import (
	"context"
	"errors"
	"time"

	"ehub/platform/auth"
	travelpb "ehub/proto/travel"
	"ehub/travel/services"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	travelpb.UnimplementedScheduledTravelServiceServer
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
		return status.Error(codes.Internal, "scheduled travel request failed")
	}
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func toTrip(trip services.Trip) *travelpb.Trip {
	tiers := make([]*travelpb.FareTier, 0, len(trip.FareTiers))
	for _, tier := range trip.FareTiers {
		tiers = append(tiers, &travelpb.FareTier{
			Key: tier.Key, Name: tier.Name, FromPrice: tier.FromPrice,
			AvailableSeats: int32(tier.AvailableSeats), Currency: tier.Currency,
		})
	}
	return &travelpb.Trip{
		Id: trip.ID, Mode: trip.Mode, ProviderId: trip.ProviderID,
		ProviderName: trip.ProviderName, Origin: trip.Origin,
		Destination: trip.Destination, DepartureAt: formatTime(trip.DepartureAt),
		ArrivalAt: formatTime(trip.ArrivalAt), VehicleName: trip.VehicleName,
		Currency: trip.Currency, AvailableSeats: int32(trip.AvailableSeats),
		LowestFare: trip.LowestFare, Status: trip.Status, FareTiers: tiers,
	}
}

func toSeat(seat services.Seat) *travelpb.Seat {
	return &travelpb.Seat{
		Code: seat.Code, RowLabel: seat.RowLabel, Number: int32(seat.Number),
		Column: int32(seat.Column), SeatType: seat.SeatType,
		FareTierKey: seat.FareTierKey, FareTierName: seat.FareTierName,
		Price: seat.Price, Currency: seat.Currency,
		IsWindow: seat.IsWindow, Status: seat.Status,
	}
}

func toBooking(booking services.Booking) *travelpb.Booking {
	seats := make([]*travelpb.BookingSeat, 0, len(booking.Seats))
	for _, seat := range booking.Seats {
		seats = append(seats, &travelpb.BookingSeat{
			Code: seat.Code, SeatType: seat.SeatType,
			FareTierKey: seat.FareTierKey, FareTierName: seat.FareTierName,
			Price: seat.Price,
		})
	}
	return &travelpb.Booking{
		Id: booking.ID, UserId: booking.UserID, TripId: booking.TripID,
		Mode: booking.Mode, ProviderName: booking.ProviderName,
		Origin: booking.Origin, Destination: booking.Destination,
		DepartureAt: formatTime(booking.DepartureAt), ArrivalAt: formatTime(booking.ArrivalAt),
		PassengerCount: int32(booking.PassengerCount), TotalAmount: booking.TotalAmount,
		Currency: booking.Currency, Status: booking.Status,
		ExpiresAt: formatTime(booking.ExpiresAt), Seats: seats,
		CreatedAt:            formatTime(booking.CreatedAt),
		PaymentStatus:        booking.PaymentStatus,
		PaymentTransactionId: booking.PaymentTransactionID,
		PaidAt:               formatOptionalTime(booking.PaidAt),
	}
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return formatTime(*value)
}

func (s *Server) ListTrips(ctx context.Context, req *travelpb.ListTripsRequest) (*travelpb.ListTripsResponse, error) {
	trips, err := s.service.ListTrips(ctx, services.TripFilter{
		Mode: req.GetMode(), Origin: req.GetOrigin(), Destination: req.GetDestination(),
		DepartureDate: req.GetDepartureDate(), PassengerCount: int(req.GetPassengerCount()),
		FareTierKey: req.GetFareTierKey(), Limit: int(req.GetLimit()), Offset: int(req.GetOffset()),
	})
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*travelpb.Trip, 0, len(trips))
	for _, trip := range trips {
		out = append(out, toTrip(trip))
	}
	return &travelpb.ListTripsResponse{Trips: out}, nil
}

func (s *Server) GetTripSeats(ctx context.Context, req *travelpb.GetTripSeatsRequest) (*travelpb.GetTripSeatsResponse, error) {
	trip, seats, err := s.service.GetTripSeats(ctx, req.GetTripId())
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*travelpb.Seat, 0, len(seats))
	for _, seat := range seats {
		out = append(out, toSeat(seat))
	}
	return &travelpb.GetTripSeatsResponse{Trip: toTrip(trip), Seats: out}, nil
}

func (s *Server) CreateBooking(ctx context.Context, req *travelpb.CreateBookingRequest) (*travelpb.CreateBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.CreateBooking(
		ctx, userID, req.GetTripId(), req.GetFareTierKey(),
		req.GetSeatCodes(), int(req.GetPassengerCount()),
	)
	if err != nil {
		return nil, mapError(err)
	}
	return &travelpb.CreateBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) GetBooking(ctx context.Context, req *travelpb.GetBookingRequest) (*travelpb.GetBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.GetBooking(ctx, userID, req.GetBookingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &travelpb.GetBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) ListMyBookings(ctx context.Context, req *travelpb.ListMyBookingsRequest) (*travelpb.ListMyBookingsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	bookings, err := s.service.ListMyBookings(
		ctx, userID, req.GetStatus(), int(req.GetLimit()), int(req.GetOffset()),
	)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*travelpb.Booking, 0, len(bookings))
	for _, booking := range bookings {
		out = append(out, toBooking(booking))
	}
	return &travelpb.ListMyBookingsResponse{Bookings: out}, nil
}

func (s *Server) CancelBooking(ctx context.Context, req *travelpb.CancelBookingRequest) (*travelpb.CancelBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.CancelBooking(ctx, userID, req.GetBookingId(), req.GetReason())
	if err != nil {
		return nil, mapError(err)
	}
	return &travelpb.CancelBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) PayBooking(ctx context.Context, req *travelpb.PayBookingRequest) (*travelpb.PayBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.PayBooking(ctx, userID, req.GetBookingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &travelpb.PayBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) CreateTrip(ctx context.Context, req *travelpb.CreateTripRequest) (*travelpb.CreateTripResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	seats := make([]services.SeatInput, 0, len(req.GetSeats()))
	for _, seat := range req.GetSeats() {
		seats = append(seats, services.SeatInput{
			Code: seat.GetCode(), RowLabel: seat.GetRowLabel(),
			Number: int(seat.GetNumber()), Column: int(seat.GetColumn()),
			SeatType: seat.GetSeatType(), FareTierKey: seat.GetFareTierKey(),
			FareTierName: seat.GetFareTierName(), Price: seat.GetPrice(),
			IsWindow: seat.GetIsWindow(),
		})
	}
	trip, err := s.service.CreateTrip(ctx, services.TripInput{
		Mode: req.GetMode(), ProviderID: req.GetProviderId(),
		ProviderName: req.GetProviderName(), Origin: req.GetOrigin(),
		Destination: req.GetDestination(), DepartureAt: req.GetDepartureAt(),
		ArrivalAt: req.GetArrivalAt(), VehicleName: req.GetVehicleName(),
		Currency: req.GetCurrency(), Seats: seats,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &travelpb.CreateTripResponse{Trip: toTrip(trip)}, nil
}
