package handlers

import (
	"errors"
	"log"
	"net/http"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

type LocationHandler struct {
	updater services.LocationUpdater
}

func NewLocationHandler(updater services.LocationUpdater) *LocationHandler {
	return &LocationHandler{updater: updater}
}

type updateLocationRequest struct {
	Latitude  *float64 `json:"lat"`
	Longitude *float64 `json:"lng"`
}

func (h *LocationHandler) Update(c *gin.Context) {
	var request updateLocationRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "lat and lng are required"})
		return
	}
	if request.Latitude == nil || request.Longitude == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "lat and lng are required"})
		return
	}
	userID, ok := c.Get("user_id")
	id, validID := userID.(string)
	if !ok || !validID || id == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	location := services.Location{Latitude: *request.Latitude, Longitude: *request.Longitude}
	if _, err := services.H3CellForLocation(location); err != nil {
		if errors.Is(err, services.ErrInvalidLocation) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "could not index coordinates"})
		return
	}
	if err := h.updater.UpdateDriverLocation(c.Request.Context(), id, location); err != nil {
		log.Printf("update driver location for %s: %v", id, err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not update driver location"})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"status": "indexed", "resolution": services.H3Resolution})
}
