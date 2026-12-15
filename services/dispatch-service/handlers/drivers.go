package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"ehub/dispatch/db"
	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

type driverFinder interface {
	NearbyDrivers(ctx context.Context, location services.Location, serviceType, vehicleType string, limit int) ([]services.DriverMatch, error)
}

type DriverStatusUpdater interface {
	SetDriverStatus(ctx context.Context, userID, status string) error
}

type DriversHandler struct {
	finder driverFinder
	status DriverStatusUpdater
}

func NewDriversHandler(finder driverFinder, status DriverStatusUpdater) *DriversHandler {
	return &DriversHandler{finder: finder, status: status}
}

func (h *DriversHandler) Nearby(c *gin.Context) {
	latitude, latErr := strconv.ParseFloat(c.Query("lat"), 64)
	longitude, lngErr := strconv.ParseFloat(c.Query("lng"), 64)
	if latErr != nil || lngErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "lat and lng are required"})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	matches, err := h.finder.NearbyDrivers(c.Request.Context(),
		services.Location{Latitude: latitude, Longitude: longitude},
		c.Query("service_type"), c.Query("vehicle_type"), limit)
	if err != nil {
		// A bad tier is the caller's mistake, not an outage.
		if errors.Is(err, services.ErrInvalidLocation) || errors.Is(err, services.ErrUnknownVehicleType) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "driver search is temporarily unavailable"})
		return
	}
	c.JSON(http.StatusOK, matches)
}

func (h *DriversHandler) SetAvailability(c *gin.Context) {
	var request struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be online or offline"})
		return
	}
	request.Status = strings.ToLower(strings.TrimSpace(request.Status))
	if request.Status != "online" && request.Status != "offline" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be online or offline"})
		return
	}
	userID, ok := c.Get("user_id")
	id, valid := userID.(string)
	if !ok || !valid || id == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	if err := h.status.SetDriverStatus(c.Request.Context(), id, request.Status); err != nil {
		if errors.Is(err, db.ErrDriverNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "driver profile not found"})
			return
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not update driver availability"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": request.Status})
}
