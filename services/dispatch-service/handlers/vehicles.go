package handlers

import (
	"context"
	"net/http"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

// vehicleLister is satisfied by services.VehicleCatalogue.
type vehicleLister interface {
	List(ctx context.Context, service string) ([]services.VehicleType, error)
}

// VehiclesHandler serves the bookable tiers so clients do not hardcode the
// catalogue. The list is public: a rider picks a tier before they are signed in
// far enough to book, and the data is reference data.
type VehiclesHandler struct {
	vehicles vehicleLister
}

func NewVehiclesHandler(vehicles vehicleLister) *VehiclesHandler {
	return &VehiclesHandler{vehicles: vehicles}
}

func (h *VehiclesHandler) List(c *gin.Context) {
	vehicles, err := h.vehicles.List(c.Request.Context(), c.Query("service_type"))
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "vehicle types are temporarily unavailable"})
		return
	}
	out := make([]gin.H, 0, len(vehicles))
	for _, vehicle := range vehicles {
		out = append(out, vehicleJSON(vehicle))
	}
	c.JSON(http.StatusOK, gin.H{"vehicle_types": out})
}

func vehicleJSON(vehicle services.VehicleType) gin.H {
	serviceList := vehicle.Services
	if serviceList == nil {
		serviceList = []string{}
	}
	return gin.H{
		"id":                 vehicle.ID,
		"key":                vehicle.Key,
		"name":               vehicle.Name,
		"vehicle_class":      vehicle.Class,
		"passenger_capacity": vehicle.PassengerCapacity,
		"cargo_capacity_kg":  vehicle.CargoCapacityKg,
		"services":           serviceList,
	}
}
