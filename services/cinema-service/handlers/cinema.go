// Package handlers serves cinema-service over HTTP/JSON. The gateway is the
// normal app-facing entry point; these routes mirror it for direct callers and
// local development.
package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"ehub/cinema/services"
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *services.Service
}

func New(service *services.Service) *Handler {
	return &Handler{service: service}
}

// Register wires the public catalogue, authenticated booking and admin
// catalogue routes. The caller supplies the router so the service can live at
// /api/v1/cinema.
func (h *Handler) Register(router *gin.Engine, secret string) {
	public := router.Group("/api/v1/cinema")
	public.GET("/movies", h.ListMovies)
	public.GET("/movies/:movieID", h.GetMovie)
	public.GET("/cinemas", h.ListCinemas)
	public.GET("/showtimes", h.ListShowtimes)
	public.GET("/showtimes/:showtimeID/seats", h.GetShowtimeSeats)

	secured := router.Group("/api/v1/cinema", auth.GinSession(secret))
	secured.POST("/bookings", h.CreateBooking)
	secured.GET("/bookings", h.ListMyBookings)
	secured.GET("/bookings/:bookingID", h.GetBooking)
	secured.POST("/bookings/:bookingID/pay", h.PayBooking)
	secured.POST("/bookings/:bookingID/cancel", h.CancelBooking)

	admin := router.Group(
		"/api/v1/cinema/admin",
		auth.GinSession(secret),
		auth.GinRequireRole("admin", "executive_admin"),
	)
	admin.POST("/movies", h.CreateMovie)
	admin.POST("/cinemas", h.CreateCinema)
	admin.POST("/showtimes", h.CreateShowtime)
}

func (h *Handler) ListMovies(c *gin.Context) {
	movies, err := h.service.ListMovies(c.Request.Context(), services.MovieFilter{
		Status: c.Query("status"),
		Query:  c.Query("query"),
		Limit:  queryInt(c, "limit", 20),
		Offset: queryInt(c, "offset", 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"movies": movies})
}

func (h *Handler) GetMovie(c *gin.Context) {
	movie, err := h.service.GetMovie(c.Request.Context(), c.Param("movieID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"movie": movie})
}

func (h *Handler) ListCinemas(c *gin.Context) {
	cinemas, err := h.service.ListCinemas(c.Request.Context(), services.CinemaFilter{
		City:   c.Query("city"),
		Query:  c.Query("query"),
		Limit:  queryInt(c, "limit", 20),
		Offset: queryInt(c, "offset", 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"cinemas": cinemas})
}

func (h *Handler) ListShowtimes(c *gin.Context) {
	showtimes, err := h.service.ListShowtimes(c.Request.Context(), services.ShowtimeFilter{
		MovieID:  c.Query("movie_id"),
		CinemaID: c.Query("cinema_id"),
		City:     c.Query("city"),
		From:     c.Query("from"),
		To:       c.Query("to"),
		Limit:    queryInt(c, "limit", 20),
		Offset:   queryInt(c, "offset", 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"showtimes": showtimes})
}

func (h *Handler) GetShowtimeSeats(c *gin.Context) {
	showtime, seats, err := h.service.GetShowtimeSeats(c.Request.Context(), c.Param("showtimeID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"showtime": showtime, "seats": seats})
}

func (h *Handler) CreateBooking(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		ShowtimeID string   `json:"showtime_id"`
		SeatCodes  []string `json:"seat_codes"`
		GuestNote  string   `json:"guest_note"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid booking body"})
		return
	}
	booking, err := h.service.CreateBooking(
		c.Request.Context(), userID, request.ShowtimeID, request.SeatCodes, request.GuestNote)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"booking": booking})
}

func (h *Handler) GetBooking(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	booking, err := h.service.GetBooking(c.Request.Context(), userID, c.Param("bookingID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"booking": booking})
}

func (h *Handler) ListMyBookings(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	bookings, err := h.service.ListMyBookings(
		c.Request.Context(), userID, c.Query("status"), queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"bookings": bookings})
}

func (h *Handler) CancelBooking(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		Reason string `json:"reason"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cancellation body"})
			return
		}
	}
	booking, err := h.service.CancelBooking(c.Request.Context(), userID, c.Param("bookingID"), request.Reason)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"booking": booking})
}

func (h *Handler) PayBooking(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	booking, err := h.service.PayBooking(c.Request.Context(), userID, c.Param("bookingID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"booking": booking})
}

func (h *Handler) CreateMovie(c *gin.Context) {
	var request struct {
		Title           string `json:"title"`
		Synopsis        string `json:"synopsis"`
		Genre           string `json:"genre"`
		AgeRating       string `json:"age_rating"`
		DurationMinutes int    `json:"duration_minutes"`
		PosterURL       string `json:"poster_url"`
		TrailerURL      string `json:"trailer_url"`
		ReleaseDate     string `json:"release_date"`
		Status          string `json:"status"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid movie body"})
		return
	}
	movie, err := h.service.CreateMovie(c.Request.Context(), services.MovieInput{
		Title: request.Title, Synopsis: request.Synopsis, Genre: request.Genre,
		AgeRating: request.AgeRating, DurationMinutes: request.DurationMinutes,
		PosterURL: request.PosterURL, TrailerURL: request.TrailerURL,
		ReleaseDate: request.ReleaseDate, Status: request.Status,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"movie": movie})
}

func (h *Handler) CreateCinema(c *gin.Context) {
	var request struct {
		Name      string  `json:"name"`
		Address   string  `json:"address"`
		City      string  `json:"city"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		Phone     string  `json:"phone"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cinema body"})
		return
	}
	cinema, err := h.service.CreateCinema(c.Request.Context(), services.CinemaInput{
		Name: request.Name, Address: request.Address, City: request.City,
		Latitude: request.Latitude, Longitude: request.Longitude, Phone: request.Phone,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"cinema": cinema})
}

func (h *Handler) CreateShowtime(c *gin.Context) {
	var request struct {
		MovieID       string  `json:"movie_id"`
		CinemaID      string  `json:"cinema_id"`
		HallName      string  `json:"hall_name"`
		StartsAt      string  `json:"starts_at"`
		PriceKES      float64 `json:"price_kes"`
		SeatRows      int     `json:"seat_rows"`
		SeatsPerRow   int     `json:"seats_per_row"`
		RowSeatCounts []int   `json:"row_seat_counts"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid showtime body"})
		return
	}
	showtime, err := h.service.CreateShowtime(c.Request.Context(), services.ShowtimeInput{
		MovieID: request.MovieID, CinemaID: request.CinemaID, HallName: request.HallName,
		StartsAt: request.StartsAt, PriceKES: request.PriceKES,
		SeatRows: request.SeatRows, SeatsPerRow: request.SeatsPerRow,
		RowSeatCounts: request.RowSeatCounts,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"showtime": showtime})
}

func writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	case errors.Is(err, services.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrInsufficientFunds), errors.Is(err, services.ErrPaymentRejected):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrPaymentUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cinema request failed"})
	}
}

func sessionUserID(c *gin.Context) (string, bool) {
	userID := strings.TrimSpace(c.GetString(auth.GinContextUserID))
	return userID, userID != ""
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := c.Query(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}
