// Package handlers serves estay-service over HTTP/JSON. The gateway is the
// normal public entry point; these routes mirror it for direct callers and
// local development.
package handlers

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"ehub/estay/services"
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *services.Service
}

func New(service *services.Service) *Handler {
	return &Handler{service: service}
}

// Register wires the public and authenticated routes. The caller supplies the
// router group so the service can live at /api/v1/estay.
func (h *Handler) Register(router *gin.Engine, secret string) {
	public := router.Group("/api/v1/estay")
	public.GET("/amenities", h.ListAmenities)
	public.GET("/listings", h.ListListings)
	public.GET("/listings/:listingID", h.GetListing)
	public.GET("/listings/:listingID/availability", h.GetListingAvailability)
	public.GET("/listings/:listingID/quote", h.QuoteBooking)

	secured := router.Group("/api/v1/estay", auth.GinSession(secret))
	secured.GET("/host/profile", h.GetHostProfile)
	secured.PUT("/host/profile", h.UpdateHostProfile)
	secured.PUT("/host/merchant", h.LinkHostMerchant)
	secured.GET("/host/listings", h.ListHostListings)
	secured.POST("/host/listings", h.CreateListing)
	secured.GET("/host/listings/:listingID", h.GetHostListing)
	secured.PUT("/host/listings/:listingID", h.UpdateListing)
	secured.POST("/host/listings/:listingID/status", h.SetListingStatus)
	secured.PUT("/host/listings/:listingID/amenities", h.SetListingAmenities)
	secured.POST("/host/listings/:listingID/photos", h.AddListingPhoto)
	secured.DELETE("/host/listings/:listingID/photos/:photoID", h.DeleteListingPhoto)
	secured.POST("/host/listings/:listingID/cover", h.SetCoverPhoto)
	secured.GET("/host/listings/:listingID/calendar", h.ListHostCalendar)
	secured.POST("/host/listings/:listingID/blocks", h.AddCalendarBlock)
	secured.DELETE("/host/listings/:listingID/blocks/:blockID", h.DeleteCalendarBlock)
	secured.GET("/host/bookings", h.ListHostBookings)
	secured.POST("/host/bookings/:bookingID/confirm", h.ConfirmBooking)
	secured.POST("/host/bookings/:bookingID/decline", h.DeclineBooking)
	secured.POST("/bookings", h.CreateBooking)
	secured.GET("/bookings", h.ListMyBookings)
	secured.GET("/bookings/:bookingID", h.GetBooking)
	secured.POST("/bookings/:bookingID/pay", h.PayBooking)
	secured.POST("/bookings/:bookingID/cancel", h.CancelBooking)
}

func (h *Handler) ListAmenities(c *gin.Context) {
	amenities, err := h.service.ListAmenities(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"amenities": amenities})
}

func (h *Handler) ListListings(c *gin.Context) {
	listings, err := h.service.ListListings(c.Request.Context(), services.ListingFilter{
		Query:        c.Query("query"),
		City:         c.Query("city"),
		Country:      c.Query("country"),
		PropertyType: c.Query("property_type"),
		HostID:       c.Query("host_id"),
		AmenityKeys:  queryList(c, "amenity_keys"),
		Guests:       queryInt(c, "guests", 0),
		Bedrooms:     queryInt(c, "bedrooms", 0),
		Beds:         queryInt(c, "beds", 0),
		Bathrooms:    queryFloat(c, "bathrooms"),
		MinPrice:     queryFloat(c, "min_price"),
		MaxPrice:     queryFloat(c, "max_price"),
		CheckIn:      c.Query("check_in"),
		CheckOut:     c.Query("check_out"),
		InstantBook:  queryBool(c, "instant_book"),
		Latitude:     queryFloat(c, "lat"),
		Longitude:    queryFloat(c, "lng"),
		RadiusKm:     queryFloat(c, "radius_km"),
		Sort:         c.Query("sort"),
		Limit:        queryInt(c, "limit", 20),
		Offset:       queryInt(c, "offset", 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listings": listings})
}

func (h *Handler) GetListing(c *gin.Context) {
	listing, err := h.service.GetListing(c.Request.Context(), c.Param("listingID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listing": listing})
}

func (h *Handler) GetListingAvailability(c *gin.Context) {
	blocks, minNights, maxNights, err := h.service.GetListingAvailability(
		c.Request.Context(), c.Param("listingID"), c.Query("from"), c.Query("to"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"blocks": blocks, "min_nights": minNights, "max_nights": maxNights})
}

func (h *Handler) QuoteBooking(c *gin.Context) {
	quote, err := h.service.QuoteBooking(
		c.Request.Context(),
		c.Param("listingID"),
		c.Query("check_in"),
		c.Query("check_out"),
		queryInt(c, "guests", 1),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, quote)
}

func (h *Handler) GetHostProfile(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	profile, err := h.service.GetHostProfile(c.Request.Context(), userID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"profile": profile})
}

func (h *Handler) UpdateHostProfile(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		DisplayName string `json:"display_name"`
		Bio         string `json:"bio"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid host profile"})
		return
	}
	profile, err := h.service.UpdateHostProfile(c.Request.Context(), userID, request.DisplayName, request.Bio)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"profile": profile})
}

func (h *Handler) LinkHostMerchant(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		MerchantID string `json:"merchant_id"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid vendor store link"})
		return
	}
	profile, err := h.service.LinkHostMerchant(c.Request.Context(), userID, request.MerchantID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"profile": profile})
}

func (h *Handler) ListHostListings(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	listings, err := h.service.ListHostListings(c.Request.Context(), userID, c.Query("status"), queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listings": listings})
}

func (h *Handler) GetHostListing(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	listing, err := h.service.GetHostListing(c.Request.Context(), userID, c.Param("listingID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listing": listing})
}

type listingInputJSON struct {
	Title        string  `json:"title"`
	Summary      string  `json:"summary"`
	Description  string  `json:"description"`
	PropertyType string  `json:"property_type"`
	AddressLine1 string  `json:"address_line1"`
	AddressLine2 string  `json:"address_line2"`
	City         string  `json:"city"`
	Region       string  `json:"region"`
	Country      string  `json:"country"`
	PostalCode   string  `json:"postal_code"`
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	MaxGuests    int     `json:"max_guests"`
	Bedrooms     int     `json:"bedrooms"`
	Beds         int     `json:"beds"`
	Bathrooms    float64 `json:"bathrooms"`
	NightlyPrice float64 `json:"nightly_price"`
	CleaningFee  float64 `json:"cleaning_fee"`
	MinNights    int     `json:"min_nights"`
	MaxNights    int     `json:"max_nights"`
	InstantBook  bool    `json:"instant_book"`
}

func (in listingInputJSON) toService() services.ListingInput {
	return services.ListingInput{
		Title: in.Title, Summary: in.Summary, Description: in.Description,
		PropertyType: in.PropertyType, AddressLine1: in.AddressLine1,
		AddressLine2: in.AddressLine2, City: in.City, Region: in.Region,
		Country: in.Country, PostalCode: in.PostalCode,
		Latitude: in.Latitude, Longitude: in.Longitude,
		MaxGuests: in.MaxGuests, Bedrooms: in.Bedrooms, Beds: in.Beds,
		Bathrooms: in.Bathrooms, NightlyPrice: in.NightlyPrice,
		CleaningFee: in.CleaningFee, MinNights: in.MinNights,
		MaxNights: in.MaxNights, InstantBook: in.InstantBook,
	}
}

func (h *Handler) CreateListing(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		Input listingInputJSON `json:"input"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid listing"})
		return
	}
	listing, err := h.service.CreateListing(c.Request.Context(), userID, request.Input.toService())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"listing": listing})
}

func (h *Handler) UpdateListing(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		Input listingInputJSON `json:"input"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid listing"})
		return
	}
	listing, err := h.service.UpdateListing(c.Request.Context(), userID, c.Param("listingID"), request.Input.toService())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listing": listing})
}

func (h *Handler) SetListingStatus(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid listing status"})
		return
	}
	listing, err := h.service.SetListingStatus(c.Request.Context(), userID, c.Param("listingID"), request.Status)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listing": listing})
}

func (h *Handler) SetListingAmenities(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		AmenityKeys []string `json:"amenity_keys"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid amenities"})
		return
	}
	listing, err := h.service.SetListingAmenities(c.Request.Context(), userID, c.Param("listingID"), request.AmenityKeys)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listing": listing})
}

func (h *Handler) AddListingPhoto(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		URL     string `json:"url"`
		Caption string `json:"caption"`
		IsCover bool   `json:"is_cover"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid photo"})
		return
	}
	listing, err := h.service.AddListingPhoto(c.Request.Context(), userID, c.Param("listingID"), request.URL, request.Caption, request.IsCover)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"listing": listing})
}

func (h *Handler) DeleteListingPhoto(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	listing, err := h.service.DeleteListingPhoto(c.Request.Context(), userID, c.Param("listingID"), c.Param("photoID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listing": listing})
}

func (h *Handler) SetCoverPhoto(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		PhotoID string `json:"photo_id"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cover photo"})
		return
	}
	listing, err := h.service.SetCoverPhoto(c.Request.Context(), userID, c.Param("listingID"), request.PhotoID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"listing": listing})
}

func (h *Handler) ListHostCalendar(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	blocks, bookings, err := h.service.ListHostCalendar(c.Request.Context(), userID, c.Param("listingID"), c.Query("from"), c.Query("to"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"blocks": blocks, "bookings": bookings})
}

func (h *Handler) AddCalendarBlock(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		StartDate string `json:"start_date"`
		EndDate   string `json:"end_date"`
		Note      string `json:"note"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid calendar block"})
		return
	}
	block, err := h.service.AddCalendarBlock(c.Request.Context(), userID, c.Param("listingID"), request.StartDate, request.EndDate, request.Note)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"block": block})
}

func (h *Handler) DeleteCalendarBlock(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	if err := h.service.DeleteCalendarBlock(c.Request.Context(), userID, c.Param("listingID"), c.Param("blockID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) CreateBooking(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	var request struct {
		ListingID string `json:"listing_id"`
		CheckIn   string `json:"check_in"`
		CheckOut  string `json:"check_out"`
		Guests    int    `json:"guests"`
		GuestNote string `json:"guest_note"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid booking"})
		return
	}
	booking, err := h.service.CreateBooking(c.Request.Context(), userID, request.ListingID, request.CheckIn, request.CheckOut, request.Guests, request.GuestNote)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"booking": booking})
}

func (h *Handler) ListMyBookings(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	bookings, err := h.service.ListMyBookings(c.Request.Context(), userID, c.Query("status"), queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"bookings": bookings})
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
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cancellation"})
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

func (h *Handler) ListHostBookings(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	bookings, err := h.service.ListHostBookings(c.Request.Context(), userID, c.Query("status"), queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"bookings": bookings})
}

func (h *Handler) ConfirmBooking(c *gin.Context) {
	userID, ok := sessionUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "valid session required"})
		return
	}
	booking, err := h.service.ConfirmBooking(c.Request.Context(), userID, c.Param("bookingID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"booking": booking})
}

func (h *Handler) DeclineBooking(c *gin.Context) {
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
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid decline"})
			return
		}
	}
	booking, err := h.service.DeclineBooking(c.Request.Context(), userID, c.Param("bookingID"), request.Reason)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"booking": booking})
}

func writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	case errors.Is(err, services.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "not allowed"})
	case errors.Is(err, services.ErrNotApproved):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrPaymentExpired), errors.Is(err, services.ErrInsufficientFunds), errors.Is(err, services.ErrPaymentRejected):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrPaymentUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	default:
		log.Printf("estay handler: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "estay request failed"})
	}
}

func sessionUserID(c *gin.Context) (string, bool) {
	value, exists := c.Get(auth.GinContextUserID)
	userID, ok := value.(string)
	return userID, exists && ok && userID != ""
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

func queryFloat(c *gin.Context, key string) float64 {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return value
}

func queryBool(c *gin.Context, key string) bool {
	value, err := strconv.ParseBool(strings.TrimSpace(c.Query(key)))
	return err == nil && value
}

// queryList accepts either repeated query values (?amenity_keys=wifi&...) or a
// comma-separated value, which is easier for the mobile client to build.
func queryList(c *gin.Context, key string) []string {
	values := c.QueryArray(key)
	out := make([]string, 0, len(values))
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}
