package handlers

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"ehub/dispatch/db"
	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

type NearbyBusinessSearcher interface {
	NearbyBusinesses(context.Context, float64, float64, float64, string, int) ([]db.NearbyBusiness, error)
}

type BusinessesHandler struct{ searcher NearbyBusinessSearcher }

func NewBusinessesHandler(searcher NearbyBusinessSearcher) *BusinessesHandler {
	return &BusinessesHandler{searcher: searcher}
}

func (h *BusinessesHandler) Nearby(c *gin.Context) {
	latitude, latErr := strconv.ParseFloat(c.Query("lat"), 64)
	longitude, lngErr := strconv.ParseFloat(c.Query("lng"), 64)
	if latErr != nil || lngErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "lat and lng are required"})
		return
	}
	location := services.Location{Latitude: latitude, Longitude: longitude}
	if _, err := services.H3CellForLocation(location); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid coordinates"})
		return
	}
	serviceType := strings.ToLower(strings.TrimSpace(c.Query("service_type")))
	if serviceType != "grocery" && serviceType != "liquor" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "service_type must be grocery or liquor"})
		return
	}
	radius, err := strconv.ParseFloat(c.DefaultQuery("radius_meters", "5000"), 64)
	if err != nil || radius <= 0 {
		radius = 5000
	}
	if radius > 50000 {
		radius = 50000
	}
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if err != nil || limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	businesses, err := h.searcher.NearbyBusinesses(c.Request.Context(), latitude, longitude, radius, serviceType, limit)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "nearby business search is temporarily unavailable"})
		return
	}
	c.JSON(http.StatusOK, businesses)
}
