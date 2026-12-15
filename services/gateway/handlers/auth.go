package handlers

import (
	"net/http"
	"strings"

	authpb "ehub/proto/auth"
	identitypb "ehub/proto/identity"

	"github.com/gin-gonic/gin"
)

const sessionCookieName = "session_token"

// SyncUser verifies a Firebase ID token upstream and mints a session JWT,
// mirroring the cookie behaviour of the auth service so the same session can be
// reused across HTTP and gRPC.
func (g *Gateway) SyncUser(c *gin.Context) {
	var req authpb.SyncUserRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Auth.SyncUser(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	if resp.GetSessionToken() != "" {
		c.SetCookie(sessionCookieName, resp.GetSessionToken(), 3600*24*7, "/", "", true, true)
	}
	writeProto(c, http.StatusOK, resp)
}

// ValidateToken reports whether a session JWT is valid and who it belongs to.
func (g *Gateway) ValidateToken(c *gin.Context) {
	var req authpb.ValidateTokenRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Auth.ValidateToken(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) GetProfile(c *gin.Context) {
	resp, err := g.clients.Auth.GetUserProfile(c.Request.Context(), &authpb.GetUserProfileRequest{})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

func (g *Gateway) UpdateProfile(c *gin.Context) {
	var req authpb.UpdateMyProfileRequest
	if !bindProto(c, &req) {
		return
	}
	resp, err := g.clients.Auth.UpdateMyProfile(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// DeleteMyAccount purges identity evidence before anonymizing the account. The
// order matters: if identity-service is unavailable the account is left intact
// so the caller can retry, rather than deleting the account while private ID
// images remain. Deleting the account anonymizes the auth row and removes its
// roles; retained order/financial rows keep their foreign key.
//
// Session JWTs are stateless, so an already-issued token is not revoked by this
// request. The cookie is cleared and auth-service ValidateToken reports the
// account invalid; clients must discard their stored token. A token-revocation
// store is the follow-up for immediate invalidation on every gateway route.
func (g *Gateway) DeleteMyAccount(c *gin.Context) {
	var req authpb.DeleteMyAccountRequest
	if !bindProto(c, &req) {
		return
	}
	if strings.TrimSpace(req.GetConfirmation()) != "DELETE" {
		writeProblem(c, http.StatusBadRequest, "type DELETE to confirm account deletion")
		return
	}
	if g.clients.Identity == nil {
		writeProblem(c, http.StatusServiceUnavailable, "identity service is not configured")
		return
	}
	if g.clients.Auth == nil {
		writeProblem(c, http.StatusServiceUnavailable, "auth service is not configured")
		return
	}
	if _, err := g.clients.Identity.DeleteMyIdentity(c.Request.Context(), &identitypb.DeleteMyIdentityRequest{}); err != nil {
		writeGRPCError(c, err)
		return
	}
	resp, err := g.clients.Auth.DeleteMyAccount(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	c.SetCookie(sessionCookieName, "", -1, "/", "", true, true)
	writeProto(c, http.StatusOK, resp)
}
