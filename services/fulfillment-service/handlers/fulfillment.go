package handlers

import (
	"errors"
	"net/http"

	"ehub/fulfillment/db"
	"ehub/fulfillment/services"

	"github.com/gin-gonic/gin"
)

type FulfillmentHandler struct {
	Store *db.Store
}

func NewFulfillmentHandler(store *db.Store) *FulfillmentHandler {
	return &FulfillmentHandler{Store: store}
}

type StatusUpdateRequest struct {
	FromStatus string `json:"from_status" binding:"required"`
	ToStatus   string `json:"to_status" binding:"required"`
}

type AssignDriverRequest struct {
	DriverID string `json:"driver_id" binding:"required"`
}

func (h *FulfillmentHandler) GetOrderStatus(c *gin.Context) {
	orderID := c.Param("id")
	if orderID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "order id is required"})
		return
	}

	status, err := h.Store.GetOrderStatus(c.Request.Context(), orderID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "order not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"order_id": orderID, "status": status})
}

func (h *FulfillmentHandler) AssignDriver(c *gin.Context) {
	orderID := c.Param("id")
	if orderID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "order id is required"})
		return
	}

	var req AssignDriverRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.DriverID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "driver_id is required"})
		return
	}

	if err := h.Store.AssignDriver(c.Request.Context(), orderID, req.DriverID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"order_id": orderID, "driver_id": req.DriverID, "status": "assigned"})
}

func (h *FulfillmentHandler) UpdateStatus(c *gin.Context) {
	orderID := c.Param("id")
	if orderID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "order id is required"})
		return
	}

	var req StatusUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	currentStatus, err := h.Store.GetOrderStatus(c.Request.Context(), orderID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "order not found"})
		return
	}

	if req.FromStatus != "" && services.NormalizeStatus(req.FromStatus) != services.NormalizeStatus(currentStatus) {
		c.JSON(http.StatusConflict, gin.H{"error": "order is not in the expected status"})
		return
	}

	nextStatus := services.NormalizeStatus(req.ToStatus)
	if !services.StatusTransitionAllowed(currentStatus, nextStatus) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid status transition", "from": currentStatus, "to": nextStatus})
		return
	}

	if err := h.Store.UpdateOrderStatus(c.Request.Context(), orderID, nextStatus); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"order_id": orderID, "status": nextStatus})
}

func (h *FulfillmentHandler) ValidateTransition(currentStatus, nextStatus string) error {
	if !services.StatusTransitionAllowed(currentStatus, nextStatus) {
		return errors.New("invalid status transition")
	}
	return nil
}
