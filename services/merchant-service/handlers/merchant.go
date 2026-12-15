package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"ehub/merchant/services"
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

type MerchantHandler struct {
	service *services.MerchantService
}

func NewMerchantHandler(service *services.MerchantService) *MerchantHandler {
	return &MerchantHandler{service: service}
}

func RequireSession(secret string) gin.HandlerFunc {
	return auth.GinSession(secret)
}

func sessionUserID(c *gin.Context) string {
	return c.GetString(auth.GinContextUserID)
}

func writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrMerchantNotFound),
		errors.Is(err, services.ErrCapabilityNotFound),
		errors.Is(err, services.ErrDocumentNotFound),
		errors.Is(err, services.ErrStaffNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrInvalidStatus),
		errors.Is(err, services.ErrInvalidDocument),
		errors.Is(err, services.ErrInvalidStaffUser),
		errors.Is(err, services.ErrInvalidStaffRole),
		errors.Is(err, services.ErrInvalidStaffStatus):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrStaffAlreadyActive):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrVerificationNotReady),
		errors.Is(err, services.ErrInvalidInvitation):
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := c.Query(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

func (h *MerchantHandler) RegisterMerchant(c *gin.Context) {
	userID := sessionUserID(c)

	var req struct {
		Name        string `json:"name" binding:"required"`
		Description string `json:"description"`
		LogoURL     string `json:"logo_url"`
		BannerURL   string `json:"banner_url"`
		PhoneNumber string `json:"phone_number"`
		Email       string `json:"email"`
		Address     string `json:"address"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	merchant, err := h.service.RegisterMerchant(c.Request.Context(), userID, req.Name, req.Description, req.LogoURL, req.BannerURL, req.PhoneNumber, req.Email, req.Address)
	if err != nil {
		writeError(c, err)
		return
	}

	c.JSON(http.StatusCreated, merchantResponse(merchant))
}

func (h *MerchantHandler) ListMyMerchants(c *gin.Context) {
	userID := sessionUserID(c)

	merchants, err := h.service.GetMerchantsForUser(c.Request.Context(), userID)
	if err != nil {
		writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, merchantListResponse(merchants))
}

// GetMerchant on the service's direct HTTP surface is owner-scoped. The public
// storefront read is served through the gateway's gRPC call, which sanitizes
// the response.
func (h *MerchantHandler) GetMerchant(c *gin.Context) {
	h.getManaged(c)
}

func (h *MerchantHandler) GetManagedMerchant(c *gin.Context) {
	h.getManaged(c)
}

func (h *MerchantHandler) getManaged(c *gin.Context) {
	merchant, role, err := h.service.GetMerchantForMember(c.Request.Context(), c.Param("id"), sessionUserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"merchant":    merchant,
		"access_role": role,
		"is_owner":    role == "owner",
		"permissions": services.PermissionsForRole(role),
	})
}

func (h *MerchantHandler) EnrollCapability(c *gin.Context) {
	merchantID := c.Param("id")
	var req struct {
		ServiceType string `json:"service_type" binding:"required"` // 'efood', 'estay', 'egrocery', etc.
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	cap, err := h.service.EnrollCapability(c.Request.Context(), merchantID, sessionUserID(c), req.ServiceType)
	if err != nil {
		writeError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{"capability": cap})
}

func (h *MerchantHandler) ListCapabilities(c *gin.Context) {
	merchantID := c.Param("id")
	caps, err := h.service.ListCapabilities(c.Request.Context(), merchantID, sessionUserID(c))
	if err != nil {
		writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"capabilities": caps})
}

// UpdateCapabilityStatus is admin-only. The route also uses GinRequireRole so
// an unprivileged session never reaches the service layer.
func (h *MerchantHandler) UpdateCapabilityStatus(c *gin.Context) {
	var req struct {
		Status string `json:"status" binding:"required"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	cap, err := h.service.UpdateCapabilityStatus(
		c.Request.Context(),
		c.Param("id"),
		c.Param("serviceType"),
		req.Status,
		sessionUserID(c),
		req.Reason,
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"capability": cap})
}

func (h *MerchantHandler) UpdateStatus(c *gin.Context) {
	merchantID := c.Param("id")
	actorID := sessionUserID(c)

	var req struct {
		Status string `json:"status" binding:"required"`
		Reason string `json:"reason"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.service.UpdateStatus(c.Request.Context(), merchantID, actorID, req.Status, req.Reason); err != nil {
		writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "status updated successfully"})
}

func (h *MerchantHandler) AddDocument(c *gin.Context) {
	var req struct {
		Type string `json:"type" binding:"required"`
		URL  string `json:"url" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	document, err := h.service.AddDocument(
		c.Request.Context(),
		c.Param("id"),
		sessionUserID(c),
		req.Type,
		req.URL,
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"document": document})
}

func (h *MerchantHandler) ListDocuments(c *gin.Context) {
	documents, err := h.service.ListDocumentsForOwner(
		c.Request.Context(),
		c.Param("id"),
		sessionUserID(c),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"documents": documents})
}

func (h *MerchantHandler) SubmitVerification(c *gin.Context) {
	merchant, err := h.service.SubmitVerification(
		c.Request.Context(),
		c.Param("id"),
		sessionUserID(c),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, merchantResponse(merchant))
}

// ReviewDocument is admin-only. The route uses GinRequireRole so an
// unprivileged session never reaches the service layer.
func (h *MerchantHandler) ReviewDocument(c *gin.Context) {
	var req struct {
		Status string `json:"status" binding:"required"`
		Notes  string `json:"notes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	document, err := h.service.ReviewDocument(
		c.Request.Context(),
		c.Param("id"),
		c.Param("documentId"),
		sessionUserID(c),
		req.Status,
		req.Notes,
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"document": document})
}

func (h *MerchantHandler) ListVerificationQueue(c *gin.Context) {
	items, total, err := h.service.ListVerificationQueue(
		c.Request.Context(),
		c.Query("status"),
		c.Query("q"),
		queryInt(c, "limit", 50),
		queryInt(c, "offset", 0),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

func (h *MerchantHandler) GetVerificationReview(c *gin.Context) {
	review, err := h.service.GetVerificationReview(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"merchant":     review.Merchant,
		"documents":    review.Documents,
		"capabilities": review.Capabilities,
		"logs":         review.Logs,
	})
}

func (h *MerchantHandler) InviteStaff(c *gin.Context) {
	var req struct {
		UserID string `json:"user_id" binding:"required"`
		Role   string `json:"role" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	member, err := h.service.InviteStaff(
		c.Request.Context(),
		c.Param("id"),
		sessionUserID(c),
		req.UserID,
		req.Role,
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"staff": member})
}

func (h *MerchantHandler) ListStaff(c *gin.Context) {
	members, err := h.service.ListStaff(c.Request.Context(), c.Param("id"), sessionUserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"staff": members})
}

func (h *MerchantHandler) UpdateStaff(c *gin.Context) {
	var req struct {
		Role   string `json:"role"`
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	member, err := h.service.UpdateStaff(
		c.Request.Context(),
		c.Param("id"),
		sessionUserID(c),
		c.Param("staffId"),
		req.Role,
		req.Status,
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"staff": member})
}

func (h *MerchantHandler) AcceptStaffInvitation(c *gin.Context) {
	var req struct {
		Token string `json:"token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	member, err := h.service.AcceptStaffInvitation(c.Request.Context(), sessionUserID(c), req.Token)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"staff": member})
}

func merchantResponse(m *services.Merchant) gin.H {
	return gin.H{"merchant": m}
}

func merchantListResponse(merchants []services.Merchant) gin.H {
	return gin.H{"merchants": merchants}
}
