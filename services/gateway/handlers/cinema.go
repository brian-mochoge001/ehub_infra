package handlers

import (
	"net/http"

	cinemapb "ehub/proto/cinema"

	"github.com/gin-gonic/gin"
)

// ListCinemaMovies returns the public film catalogue.
func (g *Gateway) ListCinemaMovies(c *gin.Context) {
	resp, err := g.clients.Cinema.ListMovies(c.Request.Context(), &cinemapb.ListMoviesRequest{
		Status: c.Query("status"),
		Query:  c.Query("query"),
		Limit:  int32(parseInt(c.Query("limit"), 20)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetCinemaMovie returns one film.
func (g *Gateway) GetCinemaMovie(c *gin.Context) {
	resp, err := g.clients.Cinema.GetMovie(c.Request.Context(), &cinemapb.GetMovieRequest{
		MovieId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListCinemas returns cinema venues, optionally filtered by city or name.
func (g *Gateway) ListCinemas(c *gin.Context) {
	resp, err := g.clients.Cinema.ListCinemas(c.Request.Context(), &cinemapb.ListCinemasRequest{
		City:   c.Query("city"),
		Query:  c.Query("query"),
		Limit:  int32(parseInt(c.Query("limit"), 20)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListCinemaShowtimes returns scheduled screenings in a time window.
func (g *Gateway) ListCinemaShowtimes(c *gin.Context) {
	resp, err := g.clients.Cinema.ListShowtimes(c.Request.Context(), &cinemapb.ListShowtimesRequest{
		MovieId:  c.Query("movie_id"),
		CinemaId: c.Query("cinema_id"),
		City:     c.Query("city"),
		From:     c.Query("from"),
		To:       c.Query("to"),
		Limit:    int32(parseInt(c.Query("limit"), 20)),
		Offset:   int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetCinemaSeats returns the seat layout and live hold/booked status.
func (g *Gateway) GetCinemaSeats(c *gin.Context) {
	resp, err := g.clients.Cinema.GetShowtimeSeats(c.Request.Context(), &cinemapb.GetShowtimeSeatsRequest{
		ShowtimeId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CreateCinemaBooking creates an unpaid seat hold for the signed-in user.
func (g *Gateway) CreateCinemaBooking(c *gin.Context) {
	var req cinemapb.CreateBookingRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Cinema.CreateBooking(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// GetCinemaBooking returns one hold owned by the caller.
func (g *Gateway) GetCinemaBooking(c *gin.Context) {
	resp, err := g.clients.Cinema.GetBooking(c.Request.Context(), &cinemapb.GetBookingRequest{
		BookingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListMyCinemaBookings returns the caller's holds and bookings.
func (g *Gateway) ListMyCinemaBookings(c *gin.Context) {
	resp, err := g.clients.Cinema.ListMyBookings(c.Request.Context(), &cinemapb.ListMyBookingsRequest{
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

// CancelCinemaBooking releases the caller's unpaid seat hold.
func (g *Gateway) CancelCinemaBooking(c *gin.Context) {
	var req cinemapb.CancelBookingRequest
	if !bindProto(c, &req) {
		return
	}
	req.BookingId = c.Param("id")
	resp, err := g.clients.Cinema.CancelBooking(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// PayCinemaBooking debits the caller's wallet and confirms the ticket booking.
func (g *Gateway) PayCinemaBooking(c *gin.Context) {
	resp, err := g.clients.Cinema.PayBooking(c.Request.Context(), &cinemapb.PayBookingRequest{
		BookingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CreateCinemaMovie adds a film to the catalogue. Admin only.
func (g *Gateway) CreateCinemaMovie(c *gin.Context) {
	var req cinemapb.CreateMovieRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Cinema.CreateMovie(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// CreateCinemaVenue adds a physical cinema. Admin only.
func (g *Gateway) CreateCinemaVenue(c *gin.Context) {
	var req cinemapb.CreateCinemaRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Cinema.CreateCinema(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// CreateCinemaShowtime schedules a screening. Admin only.
func (g *Gateway) CreateCinemaShowtime(c *gin.Context) {
	var req cinemapb.CreateShowtimeRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Cinema.CreateShowtime(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}
