package handlers

import (
	"net/http"

	dispatchpb "ehub/proto/dispatch"

	"github.com/gin-gonic/gin"
)

// FindDriver returns the best candidate driver for a pickup point.
func (g *Gateway) FindDriver(c *gin.Context) {
	var req dispatchpb.FindDriverRequest
	if !bindProto(c, &req) {
		return
	}
	if req.GetLat() == 0 || req.GetLng() == 0 {
		writeProblem(c, http.StatusBadRequest, "lat and lng are required")
		return
	}
	resp, err := g.clients.Dispatch.FindDriver(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetRoute returns the road path between two points so the mobile clients can
// draw it over OpenStreetMap. It is public for destination previews.
func (g *Gateway) GetRoute(c *gin.Context) {
	req := &dispatchpb.GetRouteRequest{
		FromLat: parseFloat(c.Query("from_lat")),
		FromLng: parseFloat(c.Query("from_lng")),
		ToLat:   parseFloat(c.Query("to_lat")),
		ToLng:   parseFloat(c.Query("to_lng")),
	}
	if (req.GetFromLat() == 0 && req.GetFromLng() == 0) || (req.GetToLat() == 0 && req.GetToLng() == 0) {
		writeProblem(c, http.StatusBadRequest, "from_lat/from_lng and to_lat/to_lng are required")
		return
	}
	resp, err := g.clients.Dispatch.GetRoute(c.Request.Context(), req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// EstimateFare returns fare estimates for the requested trip. Pickup
// coordinates are optional; when supplied they add the live H3-zone surge so
// the quote matches the fare CreateTrip will store.
func (g *Gateway) EstimateFare(c *gin.Context) {
	pickupLat := c.Query("pickup_lat")
	if pickupLat == "" {
		pickupLat = c.Query("lat")
	}
	pickupLng := c.Query("pickup_lng")
	if pickupLng == "" {
		pickupLng = c.Query("lng")
	}
	req := &dispatchpb.EstimateFareRequest{
		DistanceKm:        parseFloat(c.Query("distance_km")),
		DurationMinutes:   parseFloat(c.Query("duration_minutes")),
		Weather:           c.Query("weather"),
		Traffic:           c.Query("traffic"),
		CurrentFuelPrice:  parseFloat(c.Query("current_fuel_price")),
		BaselineFuelPrice: parseFloat(c.Query("baseline_fuel_price")),
		MinFare:           parseFloat(c.Query("min_fare")),
		VehicleTierKey:    c.Query("vehicle_tier_key"),
		PickupLat:         parseFloat(pickupLat),
		PickupLng:         parseFloat(pickupLng),
	}
	if req.GetDistanceKm() <= 0 || req.GetDurationMinutes() <= 0 {
		writeProblem(c, http.StatusBadRequest, "distance_km and duration_minutes must be greater than zero")
		return
	}
	resp, err := g.clients.Dispatch.EstimateFare(c.Request.Context(), req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// NearbyDrivers lists drivers near a point.
func (g *Gateway) NearbyDrivers(c *gin.Context) {
	req := &dispatchpb.NearbyDriversRequest{
		Lat:         parseFloat(c.Query("lat")),
		Lng:         parseFloat(c.Query("lng")),
		ServiceType: c.Query("service_type"),
		VehicleType: c.Query("vehicle_type"),
		Limit:       int32(parseInt(c.Query("limit"), 10)),
	}
	if req.GetLat() == 0 || req.GetLng() == 0 {
		writeProblem(c, http.StatusBadRequest, "lat and lng are required")
		return
	}
	resp, err := g.clients.Dispatch.NearbyDrivers(c.Request.Context(), req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListVehicleTypes returns the bookable tiers so clients do not hardcode the
// catalogue. `service_type` (ride|delivery) narrows the list.
func (g *Gateway) ListVehicleTypes(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListVehicleTypes(c.Request.Context(), &dispatchpb.ListVehicleTypesRequest{
		ServiceType: c.Query("service_type"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// UpdateDriverLocation pushes the caller's location into the driver index. The
// driver identity is taken from the session token by the dispatch service, so
// any driver_id in the body is ignored.
func (g *Gateway) UpdateDriverLocation(c *gin.Context) {
	var req dispatchpb.UpdateDriverLocationRequest
	if !bindProto(c, &req) {
		return
	}
	req.DriverId = userID(c)
	resp, err := g.clients.Dispatch.UpdateDriverLocation(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// SetDriverAvailability toggles the caller's online/offline status.
func (g *Gateway) SetDriverAvailability(c *gin.Context) {
	var req dispatchpb.SetDriverAvailabilityRequest
	if !bindProto(c, &req) {
		return
	}
	req.DriverId = userID(c)
	resp, err := g.clients.Dispatch.SetDriverAvailability(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// AutocompletePlaces proxies a place autocomplete query.
func (g *Gateway) AutocompletePlaces(c *gin.Context) {
	resp, err := g.clients.Dispatch.AutocompletePlaces(c.Request.Context(), &dispatchpb.AutocompletePlacesRequest{
		Query:        c.Query("q"),
		Lat:          parseFloat(c.Query("lat")),
		Lng:          parseFloat(c.Query("lng")),
		SessionToken: c.Query("session_token"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetPlace returns details for a single place id.
func (g *Gateway) GetPlace(c *gin.Context) {
	resp, err := g.clients.Dispatch.GetPlace(c.Request.Context(), &dispatchpb.GetPlaceRequest{
		PlaceId:      c.Param("id"),
		SessionToken: c.Query("session_token"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// NearbyBusinesses lists businesses of a miniservice type near a point.
func (g *Gateway) NearbyBusinesses(c *gin.Context) {
	req := &dispatchpb.NearbyBusinessesRequest{
		Lat:          parseFloat(c.Query("lat")),
		Lng:          parseFloat(c.Query("lng")),
		ServiceType:  c.Query("service_type"),
		RadiusMeters: parseFloat(c.Query("radius_meters")),
		Limit:        int32(parseInt(c.Query("limit"), 20)),
	}
	if req.GetLat() == 0 || req.GetLng() == 0 {
		writeProblem(c, http.StatusBadRequest, "lat and lng are required")
		return
	}
	resp, err := g.clients.Dispatch.NearbyBusinesses(c.Request.Context(), req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// RequestDelivery publishes delivery requests for the caller's order.
func (g *Gateway) RequestDelivery(c *gin.Context) {
	var req dispatchpb.RequestDeliveryRequest
	if !bindProto(c, &req) {
		return
	}
	if req.GetLiquorOrder() != nil {
		writeProblem(c, http.StatusBadRequest, "liquor orders must be handed off by liquor-service")
		return
	}
	if req.GetParentOrderId() == "" {
		writeProblem(c, http.StatusBadRequest, "parent_order_id is required")
		return
	}
	resp, err := g.clients.Dispatch.RequestDelivery(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusAccepted, resp)
}

// ListDriverTasks returns the caller's active ride and delivery tasks.
func (g *Gateway) ListDriverTasks(c *gin.Context) {
	resp, err := g.clients.Dispatch.ListDriverTasks(c.Request.Context(), &dispatchpb.ListDriverTasksRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
