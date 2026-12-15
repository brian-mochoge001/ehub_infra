package handlers

import (
	"net/http"

	fulfillmentpb "ehub/proto/fulfillment"

	"github.com/gin-gonic/gin"
)

// OrderStatus returns the current status of an order.
func (g *Gateway) OrderStatus(c *gin.Context) {
	resp, err := g.clients.Fulfillment.GetOrderStatus(c.Request.Context(), &fulfillmentpb.GetOrderStatusRequest{
		OrderId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// AssignDriver assigns a driver to an order.
func (g *Gateway) AssignDriver(c *gin.Context) {
	var req fulfillmentpb.AssignDriverRequest
	if !bindProto(c, &req) {
		return
	}
	req.OrderId = c.Param("id")
	if req.GetDriverId() == "" {
		writeProblem(c, http.StatusBadRequest, "driver_id is required")
		return
	}
	resp, err := g.clients.Fulfillment.AssignDriver(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// UpdateOrderStatus advances an order through its state machine.
func (g *Gateway) UpdateOrderStatus(c *gin.Context) {
	var req fulfillmentpb.UpdateStatusRequest
	if !bindProto(c, &req) {
		return
	}
	req.OrderId = c.Param("id")
	if req.GetToStatus() == "" {
		writeProblem(c, http.StatusBadRequest, "to_status is required")
		return
	}
	resp, err := g.clients.Fulfillment.UpdateStatus(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
