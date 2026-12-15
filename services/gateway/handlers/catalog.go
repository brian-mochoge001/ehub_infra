package handlers

import (
	"net/http"

	foodpb "ehub/proto/food"
	grocerypb "ehub/proto/grocery"

	"github.com/gin-gonic/gin"
)

func (g *Gateway) ListFoodRestaurants(c *gin.Context) {
	resp, err := g.clients.Food.ListRestaurants(c.Request.Context(), &foodpb.ListRestaurantsRequest{
		City: c.Query("city"), Query: c.Query("query"),
		Limit: int32(parseInt(c.Query("limit"), 40)), Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetFoodRestaurant(c *gin.Context) {
	resp, err := g.clients.Food.GetRestaurant(c.Request.Context(), &foodpb.GetRestaurantRequest{Id: c.Param("id")})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListFoodMenuItems(c *gin.Context) {
	resp, err := g.clients.Food.ListMenuItems(c.Request.Context(), &foodpb.ListMenuItemsRequest{
		BusinessId: c.Query("business_id"), Category: c.Query("category"),
		Query: c.Query("query"), Limit: int32(parseInt(c.Query("limit"), 100)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetFoodMenuItem(c *gin.Context) {
	resp, err := g.clients.Food.GetMenuItem(c.Request.Context(), &foodpb.GetMenuItemRequest{Id: c.Param("id")})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CreateFoodRestaurant(c *gin.Context) {
	var req foodpb.CreateRestaurantRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Food.CreateRestaurant(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) CreateFoodMenuItem(c *gin.Context) {
	var req foodpb.CreateMenuItemRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Food.CreateMenuItem(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) CreateFoodOrder(c *gin.Context) {
	var req foodpb.CreateOrderRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Food.CreateOrder(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) ListMyFoodOrders(c *gin.Context) {
	resp, err := g.clients.Food.ListMyOrders(c.Request.Context(), &foodpb.ListMyOrdersRequest{
		Limit: int32(parseInt(c.Query("limit"), 20)), Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetFoodOrder(c *gin.Context) {
	resp, err := g.clients.Food.GetOrder(c.Request.Context(), &foodpb.GetOrderRequest{Id: c.Param("id")})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CancelFoodOrder(c *gin.Context) {
	var req foodpb.CancelOrderRequest
	if !bindProto(c, &req) {
		return
	}
	req.Id = c.Param("id")
	resp, err := g.clients.Food.CancelOrder(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) PayFoodOrder(c *gin.Context) {
	resp, err := g.clients.Food.PayOrder(c.Request.Context(), &foodpb.PayOrderRequest{Id: c.Param("id")})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListGroceryStores(c *gin.Context) {
	resp, err := g.clients.Grocery.ListStores(c.Request.Context(), &grocerypb.ListStoresRequest{
		City: c.Query("city"), Query: c.Query("query"),
		Limit: int32(parseInt(c.Query("limit"), 40)), Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetGroceryStore(c *gin.Context) {
	resp, err := g.clients.Grocery.GetStore(c.Request.Context(), &grocerypb.GetStoreRequest{Id: c.Param("id")})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListGroceryProducts(c *gin.Context) {
	resp, err := g.clients.Grocery.ListProducts(c.Request.Context(), &grocerypb.ListProductsRequest{
		BusinessId: c.Query("business_id"), Category: c.Query("category"),
		Query: c.Query("query"), Limit: int32(parseInt(c.Query("limit"), 100)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetGroceryProduct(c *gin.Context) {
	resp, err := g.clients.Grocery.GetProduct(c.Request.Context(), &grocerypb.GetProductRequest{Id: c.Param("id")})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CreateGroceryStore(c *gin.Context) {
	var req grocerypb.CreateStoreRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Grocery.CreateStore(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) CreateGroceryProduct(c *gin.Context) {
	var req grocerypb.CreateProductRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Grocery.CreateProduct(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}
