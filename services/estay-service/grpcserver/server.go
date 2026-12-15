// Package grpcserver exposes estay-service over gRPC. The HTTP handlers and the
// gateway both delegate to the same service layer.
package grpcserver

import (
	"context"
	"errors"
	"time"

	"ehub/estay/services"
	"ehub/platform/auth"
	estaypb "ehub/proto/estay"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	estaypb.UnimplementedEstayServiceServer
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

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, services.ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, services.ErrForbidden):
		return status.Error(codes.PermissionDenied, "not allowed")
	case errors.Is(err, services.ErrNotApproved):
		// Keep the explanation: the host needs to know whether verification is
		// pending, the store is suspended, or eStay is not enrolled.
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, services.ErrConflict):
		return status.Error(codes.Aborted, err.Error())
	case errors.Is(err, services.ErrPaymentExpired):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, services.ErrInsufficientFunds), errors.Is(err, services.ErrPaymentRejected):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, services.ErrPaymentUnavailable):
		return status.Error(codes.Unavailable, err.Error())
	default:
		return status.Error(codes.Internal, "estay request failed")
	}
}

func (s *Server) ListAmenities(ctx context.Context, _ *estaypb.ListAmenitiesRequest) (*estaypb.ListAmenitiesResponse, error) {
	amenities, err := s.service.ListAmenities(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*estaypb.Amenity, 0, len(amenities))
	for _, amenity := range amenities {
		out = append(out, toAmenity(amenity))
	}
	return &estaypb.ListAmenitiesResponse{Amenities: out}, nil
}

func (s *Server) ListListings(ctx context.Context, req *estaypb.ListListingsRequest) (*estaypb.ListListingsResponse, error) {
	listings, err := s.service.ListListings(ctx, services.ListingFilter{
		Query:        req.GetQuery(),
		City:         req.GetCity(),
		Country:      req.GetCountry(),
		PropertyType: req.GetPropertyType(),
		HostID:       req.GetHostId(),
		AmenityKeys:  req.GetAmenityKeys(),
		Guests:       int(req.GetGuests()),
		Bedrooms:     int(req.GetBedrooms()),
		Beds:         int(req.GetBeds()),
		Bathrooms:    req.GetBathrooms(),
		MinPrice:     req.GetMinPrice(),
		MaxPrice:     req.GetMaxPrice(),
		CheckIn:      req.GetCheckIn(),
		CheckOut:     req.GetCheckOut(),
		InstantBook:  req.GetInstantBook(),
		Latitude:     req.GetLatitude(),
		Longitude:    req.GetLongitude(),
		RadiusKm:     req.GetRadiusKm(),
		Sort:         req.GetSort(),
		Limit:        int(req.GetLimit()),
		Offset:       int(req.GetOffset()),
	})
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*estaypb.Listing, 0, len(listings))
	for _, listing := range listings {
		out = append(out, toListing(listing))
	}
	return &estaypb.ListListingsResponse{Listings: out}, nil
}

func (s *Server) GetListing(ctx context.Context, req *estaypb.GetListingRequest) (*estaypb.GetListingResponse, error) {
	listing, err := s.service.GetListing(ctx, req.GetListingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.GetListingResponse{Listing: toListing(listing)}, nil
}

func (s *Server) GetListingAvailability(ctx context.Context, req *estaypb.GetListingAvailabilityRequest) (*estaypb.GetListingAvailabilityResponse, error) {
	blocks, minNights, maxNights, err := s.service.GetListingAvailability(ctx, req.GetListingId(), req.GetFrom(), req.GetTo())
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*estaypb.CalendarBlock, 0, len(blocks))
	for _, block := range blocks {
		out = append(out, toCalendarBlock(block))
	}
	return &estaypb.GetListingAvailabilityResponse{
		Blocks: out, MinNights: int32(minNights), MaxNights: int32(maxNights),
	}, nil
}

func (s *Server) QuoteBooking(ctx context.Context, req *estaypb.QuoteBookingRequest) (*estaypb.QuoteBookingResponse, error) {
	quote, err := s.service.QuoteBooking(ctx, req.GetListingId(), req.GetCheckIn(), req.GetCheckOut(), int(req.GetGuests()))
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.QuoteBookingResponse{
		ListingId: quote.ListingID, CheckIn: quote.CheckIn, CheckOut: quote.CheckOut,
		Guests: int32(quote.Guests), Nights: int32(quote.Nights),
		NightlyPrice: quote.NightlyPrice, Subtotal: quote.Subtotal,
		CleaningFee: quote.CleaningFee, ServiceFee: quote.ServiceFee,
		TotalAmount: quote.TotalAmount, Currency: quote.Currency,
		MinNights: int32(quote.MinNights), MaxNights: int32(quote.MaxNights),
		Available: quote.Available, Reason: quote.Reason,
	}, nil
}

func (s *Server) GetHostProfile(ctx context.Context, _ *estaypb.GetHostProfileRequest) (*estaypb.GetHostProfileResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	profile, err := s.service.GetHostProfile(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.GetHostProfileResponse{Profile: toHostProfile(profile)}, nil
}

func (s *Server) UpdateHostProfile(ctx context.Context, req *estaypb.UpdateHostProfileRequest) (*estaypb.UpdateHostProfileResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	profile, err := s.service.UpdateHostProfile(ctx, userID, req.GetDisplayName(), req.GetBio())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.UpdateHostProfileResponse{Profile: toHostProfile(profile)}, nil
}

func (s *Server) LinkHostMerchant(ctx context.Context, req *estaypb.LinkHostMerchantRequest) (*estaypb.LinkHostMerchantResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	profile, err := s.service.LinkHostMerchant(ctx, userID, req.GetMerchantId())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.LinkHostMerchantResponse{Profile: toHostProfile(profile)}, nil
}

func (s *Server) ListHostListings(ctx context.Context, req *estaypb.ListHostListingsRequest) (*estaypb.ListHostListingsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listings, err := s.service.ListHostListings(ctx, userID, req.GetStatus(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*estaypb.Listing, 0, len(listings))
	for _, listing := range listings {
		out = append(out, toListing(listing))
	}
	return &estaypb.ListHostListingsResponse{Listings: out}, nil
}

func (s *Server) GetHostListing(ctx context.Context, req *estaypb.GetHostListingRequest) (*estaypb.GetHostListingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listing, err := s.service.GetHostListing(ctx, userID, req.GetListingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.GetHostListingResponse{Listing: toListing(listing)}, nil
}

func (s *Server) CreateListing(ctx context.Context, req *estaypb.CreateListingRequest) (*estaypb.CreateListingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listing, err := s.service.CreateListing(ctx, userID, toListingInput(req.GetInput()))
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.CreateListingResponse{Listing: toListing(listing)}, nil
}

func (s *Server) UpdateListing(ctx context.Context, req *estaypb.UpdateListingRequest) (*estaypb.UpdateListingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listing, err := s.service.UpdateListing(ctx, userID, req.GetListingId(), toListingInput(req.GetInput()))
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.UpdateListingResponse{Listing: toListing(listing)}, nil
}

func (s *Server) SetListingStatus(ctx context.Context, req *estaypb.SetListingStatusRequest) (*estaypb.SetListingStatusResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listing, err := s.service.SetListingStatus(ctx, userID, req.GetListingId(), req.GetStatus())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.SetListingStatusResponse{Listing: toListing(listing)}, nil
}

func (s *Server) SetListingAmenities(ctx context.Context, req *estaypb.SetListingAmenitiesRequest) (*estaypb.SetListingAmenitiesResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listing, err := s.service.SetListingAmenities(ctx, userID, req.GetListingId(), req.GetAmenityKeys())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.SetListingAmenitiesResponse{Listing: toListing(listing)}, nil
}

func (s *Server) AddListingPhoto(ctx context.Context, req *estaypb.AddListingPhotoRequest) (*estaypb.AddListingPhotoResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listing, err := s.service.AddListingPhoto(ctx, userID, req.GetListingId(), req.GetUrl(), req.GetCaption(), req.GetIsCover())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.AddListingPhotoResponse{Listing: toListing(listing)}, nil
}

func (s *Server) DeleteListingPhoto(ctx context.Context, req *estaypb.DeleteListingPhotoRequest) (*estaypb.DeleteListingPhotoResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listing, err := s.service.DeleteListingPhoto(ctx, userID, req.GetListingId(), req.GetPhotoId())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.DeleteListingPhotoResponse{Listing: toListing(listing)}, nil
}

func (s *Server) SetCoverPhoto(ctx context.Context, req *estaypb.SetCoverPhotoRequest) (*estaypb.SetCoverPhotoResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	listing, err := s.service.SetCoverPhoto(ctx, userID, req.GetListingId(), req.GetPhotoId())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.SetCoverPhotoResponse{Listing: toListing(listing)}, nil
}

func (s *Server) ListHostCalendar(ctx context.Context, req *estaypb.ListHostCalendarRequest) (*estaypb.ListHostCalendarResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	blocks, bookings, err := s.service.ListHostCalendar(ctx, userID, req.GetListingId(), req.GetFrom(), req.GetTo())
	if err != nil {
		return nil, mapError(err)
	}
	outBlocks := make([]*estaypb.CalendarBlock, 0, len(blocks))
	for _, block := range blocks {
		outBlocks = append(outBlocks, toCalendarBlock(block))
	}
	outBookings := make([]*estaypb.Booking, 0, len(bookings))
	for _, booking := range bookings {
		outBookings = append(outBookings, toBooking(booking))
	}
	return &estaypb.ListHostCalendarResponse{Blocks: outBlocks, Bookings: outBookings}, nil
}

func (s *Server) AddCalendarBlock(ctx context.Context, req *estaypb.AddCalendarBlockRequest) (*estaypb.AddCalendarBlockResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	block, err := s.service.AddCalendarBlock(ctx, userID, req.GetListingId(), req.GetStartDate(), req.GetEndDate(), req.GetNote())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.AddCalendarBlockResponse{Block: toCalendarBlock(block)}, nil
}

func (s *Server) DeleteCalendarBlock(ctx context.Context, req *estaypb.DeleteCalendarBlockRequest) (*estaypb.DeleteCalendarBlockResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.service.DeleteCalendarBlock(ctx, userID, req.GetListingId(), req.GetBlockId()); err != nil {
		return nil, mapError(err)
	}
	return &estaypb.DeleteCalendarBlockResponse{}, nil
}

func (s *Server) CreateBooking(ctx context.Context, req *estaypb.CreateBookingRequest) (*estaypb.CreateBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.CreateBooking(ctx, userID, req.GetListingId(), req.GetCheckIn(), req.GetCheckOut(), int(req.GetGuests()), req.GetGuestNote())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.CreateBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) ListMyBookings(ctx context.Context, req *estaypb.ListMyBookingsRequest) (*estaypb.ListMyBookingsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	bookings, err := s.service.ListMyBookings(ctx, userID, req.GetStatus(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.ListMyBookingsResponse{Bookings: toBookings(bookings)}, nil
}

func (s *Server) GetBooking(ctx context.Context, req *estaypb.GetBookingRequest) (*estaypb.GetBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.GetBooking(ctx, userID, req.GetBookingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.GetBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) CancelBooking(ctx context.Context, req *estaypb.CancelBookingRequest) (*estaypb.CancelBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.CancelBooking(ctx, userID, req.GetBookingId(), req.GetReason())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.CancelBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) PayBooking(ctx context.Context, req *estaypb.PayBookingRequest) (*estaypb.PayBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.PayBooking(ctx, userID, req.GetBookingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.PayBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) ListHostBookings(ctx context.Context, req *estaypb.ListHostBookingsRequest) (*estaypb.ListHostBookingsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	bookings, err := s.service.ListHostBookings(ctx, userID, req.GetStatus(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.ListHostBookingsResponse{Bookings: toBookings(bookings)}, nil
}

func (s *Server) ConfirmBooking(ctx context.Context, req *estaypb.ConfirmBookingRequest) (*estaypb.ConfirmBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.ConfirmBooking(ctx, userID, req.GetBookingId())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.ConfirmBookingResponse{Booking: toBooking(booking)}, nil
}

func (s *Server) DeclineBooking(ctx context.Context, req *estaypb.DeclineBookingRequest) (*estaypb.DeclineBookingResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	booking, err := s.service.DeclineBooking(ctx, userID, req.GetBookingId(), req.GetReason())
	if err != nil {
		return nil, mapError(err)
	}
	return &estaypb.DeclineBookingResponse{Booking: toBooking(booking)}, nil
}

func toAmenity(amenity services.Amenity) *estaypb.Amenity {
	return &estaypb.Amenity{Key: amenity.Key, Label: amenity.Label, Category: amenity.Category}
}

func toPhoto(photo services.Photo) *estaypb.Photo {
	return &estaypb.Photo{
		Id: photo.ID, Url: photo.URL, Caption: photo.Caption,
		SortOrder: int32(photo.SortOrder), IsCover: photo.IsCover,
	}
}

func toListing(listing services.Listing) *estaypb.Listing {
	out := &estaypb.Listing{
		Id: listing.ID, HostId: listing.HostID, HostName: listing.HostName,
		Title: listing.Title, Summary: listing.Summary, Description: listing.Description,
		PropertyType: listing.PropertyType, AddressLine1: listing.AddressLine1,
		AddressLine2: listing.AddressLine2, City: listing.City, Region: listing.Region,
		Country: listing.Country, PostalCode: listing.PostalCode,
		Latitude: listing.Latitude, Longitude: listing.Longitude,
		MaxGuests: int32(listing.MaxGuests), Bedrooms: int32(listing.Bedrooms),
		Beds: int32(listing.Beds), Bathrooms: listing.Bathrooms,
		NightlyPrice: listing.NightlyPrice, CleaningFee: listing.CleaningFee,
		Currency: listing.Currency, MinNights: int32(listing.MinNights),
		MaxNights: int32(listing.MaxNights), InstantBook: listing.InstantBook,
		Status: listing.Status, Rating: listing.Rating, ReviewCount: int32(listing.ReviewCount),
		DistanceKm: listing.DistanceKm,
		CreatedAt:  listing.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:  listing.UpdatedAt.UTC().Format(time.RFC3339),
		Amenities:  make([]*estaypb.Amenity, 0, len(listing.Amenities)),
		Photos:     make([]*estaypb.Photo, 0, len(listing.Photos)),
	}
	for _, amenity := range listing.Amenities {
		out.Amenities = append(out.Amenities, toAmenity(amenity))
	}
	for _, photo := range listing.Photos {
		out.Photos = append(out.Photos, toPhoto(photo))
	}
	return out
}

func toListingInput(input *estaypb.ListingInput) services.ListingInput {
	if input == nil {
		return services.ListingInput{}
	}
	return services.ListingInput{
		Title: input.GetTitle(), Summary: input.GetSummary(), Description: input.GetDescription(),
		PropertyType: input.GetPropertyType(), AddressLine1: input.GetAddressLine1(),
		AddressLine2: input.GetAddressLine2(), City: input.GetCity(), Region: input.GetRegion(),
		Country: input.GetCountry(), PostalCode: input.GetPostalCode(),
		Latitude: input.GetLatitude(), Longitude: input.GetLongitude(),
		MaxGuests: int(input.GetMaxGuests()), Bedrooms: int(input.GetBedrooms()),
		Beds: int(input.GetBeds()), Bathrooms: input.GetBathrooms(),
		NightlyPrice: input.GetNightlyPrice(), CleaningFee: input.GetCleaningFee(),
		MinNights: int(input.GetMinNights()), MaxNights: int(input.GetMaxNights()),
		InstantBook: input.GetInstantBook(),
	}
}

func toHostProfile(profile services.HostProfile) *estaypb.HostProfile {
	return &estaypb.HostProfile{
		UserId: profile.UserID, DisplayName: profile.DisplayName, Bio: profile.Bio,
		MerchantId: profile.MerchantID,
		CreatedAt:  profile.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:  profile.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func toCalendarBlock(block services.CalendarBlock) *estaypb.CalendarBlock {
	return &estaypb.CalendarBlock{
		Id: block.ID, StartDate: block.StartDate, EndDate: block.EndDate,
		Kind: block.Kind, Note: block.Note,
	}
}

func toBooking(booking services.Booking) *estaypb.Booking {
	return &estaypb.Booking{
		Id: booking.ID, ListingId: booking.ListingID, ListingTitle: booking.ListingTitle,
		City: booking.City, HostId: booking.HostID, HostName: booking.HostName,
		GuestUserId: booking.GuestUserID,
		CheckIn:     booking.CheckIn.Format("2006-01-02"),
		CheckOut:    booking.CheckOut.Format("2006-01-02"),
		Guests:      int32(booking.Guests), Nights: int32(booking.Nights),
		NightlyPrice: booking.NightlyPrice, Subtotal: booking.Subtotal,
		CleaningFee: booking.CleaningFee, ServiceFee: booking.ServiceFee,
		TotalAmount: booking.TotalAmount, Currency: booking.Currency,
		Status: booking.Status, GuestNote: booking.GuestNote, HostNote: booking.HostNote,
		PaymentStatus:        booking.PaymentStatus,
		PaymentTransactionId: booking.PaymentTransactionID,
		PaidAt:               formatOptionalTime(booking.PaidAt),
		PaymentExpiresAt:     formatOptionalTime(booking.PaymentExpiresAt),
		CreatedAt:            booking.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:            booking.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func toBookings(bookings []services.Booking) []*estaypb.Booking {
	out := make([]*estaypb.Booking, 0, len(bookings))
	for _, booking := range bookings {
		out = append(out, toBooking(booking))
	}
	return out
}
