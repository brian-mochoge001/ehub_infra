package handlers

import (
	"net/http"

	merchantpb "ehub/proto/merchant"

	"github.com/gin-gonic/gin"
)

func (g *Gateway) RegisterMerchant(c *gin.Context) {
	var req merchantpb.RegisterMerchantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	resp, err := g.clients.Merchant.RegisterMerchant(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) GetMerchant(c *gin.Context) {
	resp, err := g.clients.Merchant.GetMerchant(c.Request.Context(), &merchantpb.GetMerchantRequest{
		MerchantId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	// The storefront is public; owner and contact details are not.
	if merchant := resp.GetMerchant(); merchant != nil {
		merchant.OwnerId = ""
		merchant.PhoneNumber = ""
		merchant.Email = ""
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetManagedMerchant(c *gin.Context) {
	resp, err := g.clients.Merchant.GetManagedMerchant(c.Request.Context(), &merchantpb.GetManagedMerchantRequest{
		MerchantId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListMyMerchants(c *gin.Context) {
	resp, err := g.clients.Merchant.ListMyMerchants(c.Request.Context(), &merchantpb.ListMyMerchantsRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) EnrollMerchantCapability(c *gin.Context) {
	var req merchantpb.EnrollCapabilityRequest
	req.MerchantId = c.Param("id")
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	resp, err := g.clients.Merchant.EnrollCapability(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) ListMerchantCapabilities(c *gin.Context) {
	resp, err := g.clients.Merchant.ListCapabilities(c.Request.Context(), &merchantpb.ListCapabilitiesRequest{
		MerchantId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) UpdateMerchantCapabilityStatus(c *gin.Context) {
	var req merchantpb.UpdateCapabilityStatusRequest
	req.MerchantId = c.Param("id")
	req.ServiceType = c.Param("service")
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	resp, err := g.clients.Merchant.UpdateCapabilityStatus(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) UpdateMerchantStatus(c *gin.Context) {
	var req merchantpb.UpdateStatusRequest
	req.MerchantId = c.Param("id")
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	resp, err := g.clients.Merchant.UpdateStatus(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) AddMerchantDocument(c *gin.Context) {
	var req merchantpb.AddMerchantDocumentRequest
	req.MerchantId = c.Param("id")
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp, err := g.clients.Merchant.AddMerchantDocument(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) ListMerchantDocuments(c *gin.Context) {
	resp, err := g.clients.Merchant.ListMerchantDocuments(c.Request.Context(), &merchantpb.ListMerchantDocumentsRequest{
		MerchantId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) SubmitMerchantVerification(c *gin.Context) {
	resp, err := g.clients.Merchant.SubmitVerification(c.Request.Context(), &merchantpb.SubmitVerificationRequest{
		MerchantId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ReviewMerchantDocument(c *gin.Context) {
	var req merchantpb.ReviewMerchantDocumentRequest
	req.MerchantId = c.Param("merchantId")
	req.DocumentId = c.Param("documentId")
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp, err := g.clients.Merchant.ReviewMerchantDocument(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListVerificationQueue(c *gin.Context) {
	resp, err := g.clients.Merchant.ListVerificationQueue(c.Request.Context(), &merchantpb.ListVerificationQueueRequest{
		Status: c.Query("status"),
		Query:  c.Query("q"),
		Limit:  int32(parseInt(c.Query("limit"), 50)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetVerificationReview(c *gin.Context) {
	resp, err := g.clients.Merchant.GetVerificationReview(c.Request.Context(), &merchantpb.GetVerificationReviewRequest{
		MerchantId: c.Param("merchantId"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) InviteMerchantStaff(c *gin.Context) {
	var req merchantpb.InviteMerchantStaffRequest
	req.MerchantId = c.Param("id")
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp, err := g.clients.Merchant.InviteMerchantStaff(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) ListMerchantStaff(c *gin.Context) {
	resp, err := g.clients.Merchant.ListMerchantStaff(c.Request.Context(), &merchantpb.ListMerchantStaffRequest{
		MerchantId: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) UpdateMerchantStaff(c *gin.Context) {
	var req merchantpb.UpdateMerchantStaffRequest
	req.MerchantId = c.Param("id")
	req.StaffId = c.Param("staffId")
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp, err := g.clients.Merchant.UpdateMerchantStaff(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) AcceptMerchantStaffInvitation(c *gin.Context) {
	var req merchantpb.AcceptMerchantStaffInvitationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp, err := g.clients.Merchant.AcceptMerchantStaffInvitation(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
