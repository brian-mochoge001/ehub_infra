package handlers

import (
	"net/http"

	liquorpb "ehub/proto/liquor"

	"github.com/gin-gonic/gin"
)

func (g *Gateway) ListLiquorCategories(c *gin.Context) {
	resp, err := g.clients.Liquor.ListCategories(c.Request.Context(), &liquorpb.ListCategoriesRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListLiquorStores(c *gin.Context) {
	resp, err := g.clients.Liquor.ListStores(c.Request.Context(), &liquorpb.ListStoresRequest{
		City:   c.Query("city"),
		Query:  c.Query("query"),
		Limit:  int32(parseInt(c.Query("limit"), 20)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListLiquorProducts(c *gin.Context) {
	resp, err := g.clients.Liquor.ListProducts(c.Request.Context(), &liquorpb.ListProductsRequest{
		StoreId:      c.Query("store_id"),
		CategorySlug: c.Query("category"),
		Query:        c.Query("query"),
		Limit:        int32(parseInt(c.Query("limit"), 20)),
		Offset:       int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetLiquorProduct(c *gin.Context) {
	resp, err := g.clients.Liquor.GetProduct(c.Request.Context(), &liquorpb.GetProductRequest{
		Id: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CreateLiquorOrder creates an unpaid stock hold. It fails closed unless
// identity-service confirms an approved, 18+ national-ID verification.
func (g *Gateway) CreateLiquorOrder(c *gin.Context) {
	var req liquorpb.CreateOrderRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Liquor.CreateOrder(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) ListMyLiquorOrders(c *gin.Context) {
	resp, err := g.clients.Liquor.ListMyOrders(c.Request.Context(), &liquorpb.ListMyOrdersRequest{
		Limit:  int32(parseInt(c.Query("limit"), 20)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetLiquorOrder(c *gin.Context) {
	resp, err := g.clients.Liquor.GetOrder(c.Request.Context(), &liquorpb.GetOrderRequest{
		Id: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CancelLiquorOrder(c *gin.Context) {
	var req liquorpb.CancelOrderRequest
	if !bindProto(c, &req) {
		return
	}
	req.Id = c.Param("id")
	resp, err := g.clients.Liquor.CancelOrder(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// PayLiquorOrder debits the caller's wallet for an existing unpaid order. The
// order total is read server-side; the client cannot supply or change it.
func (g *Gateway) PayLiquorOrder(c *gin.Context) {
	resp, err := g.clients.Liquor.PayOrder(c.Request.Context(), &liquorpb.PayOrderRequest{
		Id: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// RequestLiquorOrderDelivery retries the paid order's dispatch handoff. The
// liquor service loads trusted merchant/address details and calls dispatch.
func (g *Gateway) RequestLiquorOrderDelivery(c *gin.Context) {
	resp, err := g.clients.Liquor.RequestOrderDelivery(c.Request.Context(), &liquorpb.RequestOrderDeliveryRequest{
		Id: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusAccepted, resp)
}

func (g *Gateway) CreateLiquorStore(c *gin.Context) {
	var req liquorpb.CreateStoreRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Liquor.CreateStore(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) CreateLiquorProduct(c *gin.Context) {
	var req liquorpb.CreateProductRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Liquor.CreateProduct(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) UpdateLiquorProductStock(c *gin.Context) {
	var req liquorpb.UpdateProductStockRequest
	if !bindProto(c, &req) {
		return
	}
	req.Id = c.Param("id")
	resp, err := g.clients.Liquor.UpdateProductStock(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
