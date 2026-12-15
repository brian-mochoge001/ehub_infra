package handlers

import (
	"net/http"

	grocerypb "ehub/proto/grocery"

	"github.com/gin-gonic/gin"
)

func (g *Gateway) CreateGroceryOrder(c *gin.Context) {
	var req grocerypb.CreateOrderRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Grocery.CreateOrder(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) ListMyGroceryOrders(c *gin.Context) {
	resp, err := g.clients.Grocery.ListMyOrders(c.Request.Context(), &grocerypb.ListMyOrdersRequest{
		Limit: int32(parseInt(c.Query("limit"), 20)), Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetGroceryOrder(c *gin.Context) {
	resp, err := g.clients.Grocery.GetOrder(c.Request.Context(), &grocerypb.GetOrderRequest{Id: c.Param("id")})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CancelGroceryOrder(c *gin.Context) {
	var req grocerypb.CancelOrderRequest
	if !bindProto(c, &req) {
		return
	}
	req.Id = c.Param("id")
	resp, err := g.clients.Grocery.CancelOrder(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) PayGroceryOrder(c *gin.Context) {
	resp, err := g.clients.Grocery.PayOrder(c.Request.Context(), &grocerypb.PayOrderRequest{Id: c.Param("id")})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
