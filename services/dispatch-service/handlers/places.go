package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

type PlacesHandler struct {
	places services.PlacesSearch
}

func NewPlacesHandler(places services.PlacesSearch) *PlacesHandler {
	return &PlacesHandler{places: places}
}

func (h *PlacesHandler) Autocomplete(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	if len([]rune(query)) < 3 {
		c.JSON(http.StatusOK, gin.H{"suggestions": []services.PlaceSuggestion{}})
		return
	}
	bias, err := locationBias(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "lat and lng must be valid and provided together"})
		return
	}
	suggestions, err := h.places.Autocomplete(c.Request.Context(), query, bias, c.Query("session_token"))
	if err != nil {
		if errors.Is(err, services.ErrPlacesUnavailable) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "places search is temporarily unavailable"})
			return
		}
		if errors.Is(err, services.ErrInvalidBias) || errors.Is(err, services.ErrQueryTooShort) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "places search failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"suggestions": suggestions})
}

func (h *PlacesHandler) GetPlace(c *gin.Context) {
	place, err := h.places.GetPlace(c.Request.Context(), c.Param("placeID"), c.Query("session_token"))
	if err != nil {
		if errors.Is(err, services.ErrPlaceNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "place not found"})
			return
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "place details are temporarily unavailable"})
		return
	}
	c.JSON(http.StatusOK, place)
}

func locationBias(c *gin.Context) (*services.Location, error) {
	latitudeText, hasLatitude := c.GetQuery("lat")
	longitudeText, hasLongitude := c.GetQuery("lng")
	if !hasLatitude && !hasLongitude {
		return nil, nil
	}
	if !hasLatitude || !hasLongitude {
		return nil, services.ErrInvalidBias
	}
	latitude, latitudeErr := strconv.ParseFloat(latitudeText, 64)
	longitude, longitudeErr := strconv.ParseFloat(longitudeText, 64)
	if latitudeErr != nil || longitudeErr != nil {
		return nil, services.ErrInvalidBias
	}
	location := services.Location{Latitude: latitude, Longitude: longitude}
	if _, err := services.H3CellForLocation(location); err != nil {
		return nil, services.ErrInvalidBias
	}
	return &location, nil
}
