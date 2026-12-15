package handlers

import (
	"net/http"

	marketplacepb "ehub/proto/marketplace"

	"github.com/gin-gonic/gin"
)

// ListProducts lists B2B catalog products. Category filters include descendants
// by default so tapping "Electronics" also returns its phones and laptops.
func (g *Gateway) ListProducts(c *gin.Context) {
	categoryID := c.Query("category_id")
	includeDescendants := parseBool(c.Query("include_descendants"))
	if c.Query("include_descendants") == "" && categoryID != "" {
		includeDescendants = true
	}
	search := c.Query("q")
	if search == "" {
		search = c.Query("search")
	}

	resp, err := g.clients.MarketB2B.ListProducts(c.Request.Context(), &marketplacepb.ListProductsRequest{
		Limit:              int32(parseInt(c.Query("limit"), 20)),
		Offset:             int32(parseInt(c.Query("offset"), 0)),
		IsFeatured:         parseBool(c.Query("featured")),
		IsFlashSale:        parseBool(c.Query("flash_sale")),
		CategoryId:         categoryID,
		BrandId:            c.Query("brand_id"),
		ModelId:            c.Query("model_id"),
		Search:             search,
		OnSale:             parseBool(c.Query("on_sale")),
		NormalSale:         parseBool(c.Query("normal_sale")),
		IncludeDescendants: includeDescendants,
		MinPrice:           c.Query("min_price"),
		MaxPrice:           c.Query("max_price"),
		Sort:               c.Query("sort"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetProduct returns a single B2B product.
func (g *Gateway) GetProduct(c *gin.Context) {
	resp, err := g.clients.MarketB2B.GetProduct(c.Request.Context(), &marketplacepb.GetProductRequest{
		ProductId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListCategories lists B2B product categories.
func (g *Gateway) ListCategories(c *gin.Context) {
	resp, err := g.clients.MarketB2B.ListCategories(c.Request.Context(), &marketplacepb.ListCategoriesRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListBrands lists brands available in the B2B catalogue, optionally scoped to
// a category subtree.
func (g *Gateway) ListBrands(c *gin.Context) {
	categoryID := c.Query("category_id")
	includeDescendants := parseBool(c.Query("include_descendants"))
	if c.Query("include_descendants") == "" && categoryID != "" {
		includeDescendants = true
	}
	resp, err := g.clients.MarketB2B.ListBrands(c.Request.Context(), &marketplacepb.ListBrandsRequest{
		CategoryId:         categoryID,
		IncludeDescendants: includeDescendants,
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListModels lists product models, optionally scoped to a brand and category.
func (g *Gateway) ListModels(c *gin.Context) {
	resp, err := g.clients.MarketB2B.ListModels(c.Request.Context(), &marketplacepb.ListModelsRequest{
		BrandId:    c.Query("brand_id"),
		CategoryId: c.Query("category_id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// ListListings lists C2C marketplace listings.
func (g *Gateway) ListListings(c *gin.Context) {
	resp, err := g.clients.MarketC2C.ListListings(c.Request.Context(), &marketplacepb.ListListingsRequest{
		SellerId: c.Query("seller_id"),
		Limit:    int32(parseInt(c.Query("limit"), 20)),
		Offset:   int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetListing returns a single C2C listing.
func (g *Gateway) GetListing(c *gin.Context) {
	resp, err := g.clients.MarketC2C.GetListing(c.Request.Context(), &marketplacepb.GetListingRequest{
		ListingId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CreateListing creates a C2C listing owned by the caller.
func (g *Gateway) CreateListing(c *gin.Context) {
	var req marketplacepb.CreateListingRequest
	if !bindProto(c, &req) {
		return
	}
	req.UserId = userID(c)
	resp, err := g.clients.MarketC2C.CreateListing(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}
