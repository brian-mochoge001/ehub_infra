package handlers

import (
	"io"
	"net/http"

	identitypb "ehub/proto/identity"

	"github.com/gin-gonic/gin"
)

const maxIdentityEvidenceBytes = 5 << 20

// UploadIdentityEvidence accepts one private ID/selfie image. The body is raw
// image bytes; the kind comes from ?kind=front|back|selfie.
func (g *Gateway) UploadIdentityEvidence(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxIdentityEvidenceBytes+1)
	content, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeProblem(c, http.StatusRequestEntityTooLarge, "evidence must be 5MB or smaller")
		return
	}
	resp, err := g.clients.Identity.UploadEvidence(c.Request.Context(), &identitypb.UploadEvidenceRequest{
		Kind:        c.Query("kind"),
		ContentType: c.ContentType(),
		Content:     content,
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// SubmitIdentityVerification opens a manual review after the caller uploads
// front/back/selfie evidence.
func (g *Gateway) SubmitIdentityVerification(c *gin.Context) {
	var req identitypb.SubmitVerificationRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Identity.SubmitVerification(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

func (g *Gateway) GetMyIdentityVerification(c *gin.Context) {
	resp, err := g.clients.Identity.GetMyVerification(c.Request.Context(), &identitypb.GetMyVerificationRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// GetIdentityEligibility exposes the same age-gate decision liquor-service uses
// so the client can show whether the account may order. The order write still
// performs the authoritative check; this route never grants eligibility.
func (g *Gateway) GetIdentityEligibility(c *gin.Context) {
	resp, err := g.clients.Identity.CheckLiquorEligibility(c.Request.Context(), &identitypb.CheckLiquorEligibilityRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) CancelMyIdentityVerification(c *gin.Context) {
	resp, err := g.clients.Identity.CancelMyVerification(c.Request.Context(), &identitypb.CancelMyVerificationRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) DeleteMyIdentity(c *gin.Context) {
	resp, err := g.clients.Identity.DeleteMyIdentity(c.Request.Context(), &identitypb.DeleteMyIdentityRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) ListIdentityVerificationQueue(c *gin.Context) {
	resp, err := g.clients.Identity.ListVerificationQueue(c.Request.Context(), &identitypb.ListVerificationQueueRequest{
		Status: c.Query("status"),
		Limit:  int32(parseInt(c.Query("limit"), 50)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetIdentityVerification(c *gin.Context) {
	resp, err := g.clients.Identity.GetVerification(c.Request.Context(), &identitypb.GetVerificationRequest{
		Id: c.Param("id"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) DownloadIdentityEvidence(c *gin.Context) {
	resp, err := g.clients.Identity.DownloadEvidence(c.Request.Context(), &identitypb.DownloadEvidenceRequest{
		VerificationId: c.Param("id"),
		Kind:           c.Param("kind"),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, resp.GetContentType(), resp.GetContent())
}

func (g *Gateway) ReviewIdentityVerification(c *gin.Context) {
	var req identitypb.ReviewVerificationRequest
	if !bindProto(c, &req) {
		return
	}
	req.Id = c.Param("id")
	resp, err := g.clients.Identity.ReviewVerification(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
