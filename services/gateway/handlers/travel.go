package handlers

import (
	"net/http"

	travelpb "ehub/proto/travel"

	"github.com/gin-gonic/gin"
)

func (g *Gateway) ListTravelTrips(c *gin.Context) {
	resp, err := g.clients.Travel.ListTrips(c.Request.Context(), &travelpb.ListTripsRequest{
		Mode: c.Query("mode"), Origin: c.Query("origin"),
		Destination: c.Query("destination"), DepartureDate: c.Query("departure_date"),
		PassengerCount: int32(parseInt(c.Query("passenger_count"), 1)),
		FareTierKey:    c.Query("fare_tier_key"),
		Limit:          int32(parseInt(c.Query("limit"), 50)),
		Offset:         int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetTravelTripSeats(c *gin.Context) {
	resp, err := g.clients.Travel.GetTripSeats(c.Request.Context(), &travelpb.GetTripSeatsRequest{
		TripId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CreateTravelBooking(c *gin.Context) {
	var req travelpb.CreateBookingRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Travel.CreateBooking(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) GetTravelBooking(c *gin.Context) {
	resp, err := g.clients.Travel.GetBooking(c.Request.Context(), &travelpb.GetBookingRequest{
		BookingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListMyTravelBookings(c *gin.Context) {
	resp, err := g.clients.Travel.ListMyBookings(c.Request.Context(), &travelpb.ListMyBookingsRequest{
		Status: c.Query("status"), Limit: int32(parseInt(c.Query("limit"), 50)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CancelTravelBooking(c *gin.Context) {
	var req travelpb.CancelBookingRequest
	if !bindProto(c, &req) {
		return
	}
	req.BookingId = c.Param("id")
	resp, err := g.clients.Travel.CancelBooking(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) PayTravelBooking(c *gin.Context) {
	resp, err := g.clients.Travel.PayBooking(c.Request.Context(), &travelpb.PayBookingRequest{
		BookingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CreateTravelTrip(c *gin.Context) {
	var req travelpb.CreateTripRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Travel.CreateTrip(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}
