package handlers

import (
	"net/http"

	estaypb "ehub/proto/estay"

	"github.com/gin-gonic/gin"
)

// ListAmenities returns the accommodation amenity catalogue.
func (g *Gateway) ListAmenities(c *gin.Context) {
	resp, err := g.clients.Estay.ListAmenities(c.Request.Context(), &estaypb.ListAmenitiesRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListListings searches published stays. Dates are optional and must be
// supplied as a pair.
func (g *Gateway) ListStayListings(c *gin.Context) {
	resp, err := g.clients.Estay.ListListings(c.Request.Context(), &estaypb.ListListingsRequest{
		Query:        c.Query("query"),
		City:         c.Query("city"),
		Country:      c.Query("country"),
		PropertyType: c.Query("property_type"),
		HostId:       c.Query("host_id"),
		AmenityKeys:  parseList(c.QueryArray("amenity_keys")),
		Guests:       int32(parseInt(c.Query("guests"), 0)),
		Bedrooms:     int32(parseInt(c.Query("bedrooms"), 0)),
		Beds:         int32(parseInt(c.Query("beds"), 0)),
		Bathrooms:    parseFloat(c.Query("bathrooms")),
		MinPrice:     parseFloat(c.Query("min_price")),
		MaxPrice:     parseFloat(c.Query("max_price")),
		CheckIn:      c.Query("check_in"),
		CheckOut:     c.Query("check_out"),
		InstantBook:  parseBool(c.Query("instant_book")),
		Latitude:     parseFloat(c.Query("lat")),
		Longitude:    parseFloat(c.Query("lng")),
		RadiusKm:     parseFloat(c.Query("radius_km")),
		Sort:         c.Query("sort"),
		Limit:        int32(parseInt(c.Query("limit"), 20)),
		Offset:       int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetListing returns one published stay.
func (g *Gateway) GetStayListing(c *gin.Context) {
	resp, err := g.clients.Estay.GetListing(c.Request.Context(), &estaypb.GetListingRequest{
		ListingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetListingAvailability returns booked and host-blocked date ranges.
func (g *Gateway) GetListingAvailability(c *gin.Context) {
	resp, err := g.clients.Estay.GetListingAvailability(c.Request.Context(), &estaypb.GetListingAvailabilityRequest{
		ListingId: c.Param("id"),
		From:      c.Query("from"),
		To:        c.Query("to"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// QuoteStayBooking returns the server-priced total for a prospective stay.
func (g *Gateway) QuoteStayBooking(c *gin.Context) {
	resp, err := g.clients.Estay.QuoteBooking(c.Request.Context(), &estaypb.QuoteBookingRequest{
		ListingId: c.Param("id"),
		CheckIn:   c.Query("check_in"),
		CheckOut:  c.Query("check_out"),
		Guests:    int32(parseInt(c.Query("guests"), 1)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetHostProfile returns (and lazily creates) the caller's host profile.
func (g *Gateway) GetHostProfile(c *gin.Context) {
	resp, err := g.clients.Estay.GetHostProfile(c.Request.Context(), &estaypb.GetHostProfileRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// UpdateHostProfile changes the caller's public host name and bio.
func (g *Gateway) UpdateHostProfile(c *gin.Context) {
	var req estaypb.UpdateHostProfileRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Estay.UpdateHostProfile(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// LinkHostMerchant ties the host workspace to one of the caller's merchant
// stores. An empty merchant_id unlinks it after published listings are cleared.
func (g *Gateway) LinkHostMerchant(c *gin.Context) {
	var req estaypb.LinkHostMerchantRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Estay.LinkHostMerchant(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListHostListings returns every listing owned by the caller, including drafts.
func (g *Gateway) ListHostListings(c *gin.Context) {
	resp, err := g.clients.Estay.ListHostListings(c.Request.Context(), &estaypb.ListHostListingsRequest{
		Status: c.Query("status"),
		Limit:  int32(parseInt(c.Query("limit"), 50)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetHostListing returns one listing owned by the caller, regardless of status.
func (g *Gateway) GetHostListing(c *gin.Context) {
	resp, err := g.clients.Estay.GetHostListing(c.Request.Context(), &estaypb.GetHostListingRequest{
		ListingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CreateListing creates a draft listing owned by the caller.
func (g *Gateway) CreateStayListing(c *gin.Context) {
	var req estaypb.CreateListingRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Estay.CreateListing(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// UpdateListing edits the writable fields of a listing owned by the caller.
func (g *Gateway) UpdateListing(c *gin.Context) {
	var req estaypb.UpdateListingRequest
	if !bindProto(c, &req) {
		return
	}
	req.ListingId = c.Param("id")
	resp, err := g.clients.Estay.UpdateListing(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// SetListingStatus publishes, pauses, archives or re-drafts a listing.
func (g *Gateway) SetListingStatus(c *gin.Context) {
	var req estaypb.SetListingStatusRequest
	if !bindProto(c, &req) {
		return
	}
	req.ListingId = c.Param("id")
	resp, err := g.clients.Estay.SetListingStatus(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ReplaceListingAmenities sets the complete amenity set for a listing.
func (g *Gateway) ReplaceListingAmenities(c *gin.Context) {
	var req estaypb.SetListingAmenitiesRequest
	if !bindProto(c, &req) {
		return
	}
	req.ListingId = c.Param("id")
	resp, err := g.clients.Estay.SetListingAmenities(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// AddListingPhoto appends a photo to a listing.
func (g *Gateway) AddListingPhoto(c *gin.Context) {
	var req estaypb.AddListingPhotoRequest
	if !bindProto(c, &req) {
		return
	}
	req.ListingId = c.Param("id")
	resp, err := g.clients.Estay.AddListingPhoto(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// DeleteListingPhoto removes a photo and promotes another cover if needed.
func (g *Gateway) DeleteListingPhoto(c *gin.Context) {
	resp, err := g.clients.Estay.DeleteListingPhoto(c.Request.Context(), &estaypb.DeleteListingPhotoRequest{
		ListingId: c.Param("id"),
		PhotoId:   c.Param("photoId"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// SetListingCoverPhoto chooses the listing's cover image.
func (g *Gateway) SetListingCoverPhoto(c *gin.Context) {
	var req estaypb.SetCoverPhotoRequest
	if !bindProto(c, &req) {
		return
	}
	req.ListingId = c.Param("id")
	resp, err := g.clients.Estay.SetCoverPhoto(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListHostCalendar returns bookings and blackout ranges for one listing.
func (g *Gateway) ListHostCalendar(c *gin.Context) {
	resp, err := g.clients.Estay.ListHostCalendar(c.Request.Context(), &estaypb.ListHostCalendarRequest{
		ListingId: c.Param("id"),
		From:      c.Query("from"),
		To:        c.Query("to"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// AddCalendarBlock blackouts a date range.
func (g *Gateway) AddCalendarBlock(c *gin.Context) {
	var req estaypb.AddCalendarBlockRequest
	if !bindProto(c, &req) {
		return
	}
	req.ListingId = c.Param("id")
	resp, err := g.clients.Estay.AddCalendarBlock(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// DeleteCalendarBlock removes a host blackout.
func (g *Gateway) DeleteCalendarBlock(c *gin.Context) {
	_, err := g.clients.Estay.DeleteCalendarBlock(c.Request.Context(), &estaypb.DeleteCalendarBlockRequest{
		ListingId: c.Param("id"),
		BlockId:   c.Param("blockId"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// CreateBooking reserves a published listing for the caller.
func (g *Gateway) CreateStayBooking(c *gin.Context) {
	var req estaypb.CreateBookingRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Estay.CreateBooking(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// ListMyStayBookings returns the caller's guest reservations.
func (g *Gateway) ListMyStayBookings(c *gin.Context) {
	resp, err := g.clients.Estay.ListMyBookings(c.Request.Context(), &estaypb.ListMyBookingsRequest{
		Status: c.Query("status"),
		Limit:  int32(parseInt(c.Query("limit"), 50)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetStayBooking returns one reservation the caller is party to.
func (g *Gateway) GetStayBooking(c *gin.Context) {
	resp, err := g.clients.Estay.GetBooking(c.Request.Context(), &estaypb.GetBookingRequest{
		BookingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CancelStayBooking withdraws the caller's reservation before check-in.
func (g *Gateway) CancelStayBooking(c *gin.Context) {
	var req estaypb.CancelBookingRequest
	if !bindProto(c, &req) {
		return
	}
	req.BookingId = c.Param("id")
	resp, err := g.clients.Estay.CancelBooking(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// PayStayBooking pays a host-confirmed stay from the caller's wallet.
func (g *Gateway) PayStayBooking(c *gin.Context) {
	resp, err := g.clients.Estay.PayBooking(c.Request.Context(), &estaypb.PayBookingRequest{
		BookingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListHostStayBookings returns booking requests across the caller's listings.
func (g *Gateway) ListHostStayBookings(c *gin.Context) {
	resp, err := g.clients.Estay.ListHostBookings(c.Request.Context(), &estaypb.ListHostBookingsRequest{
		Status: c.Query("status"),
		Limit:  int32(parseInt(c.Query("limit"), 50)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ConfirmStayBooking accepts a pending host booking request.
func (g *Gateway) ConfirmStayBooking(c *gin.Context) {
	resp, err := g.clients.Estay.ConfirmBooking(c.Request.Context(), &estaypb.ConfirmBookingRequest{
		BookingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// DeclineStayBooking rejects a pending host booking request.
func (g *Gateway) DeclineStayBooking(c *gin.Context) {
	var req estaypb.DeclineBookingRequest
	if !bindProto(c, &req) {
		return
	}
	req.BookingId = c.Param("id")
	resp, err := g.clients.Estay.DeclineBooking(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
