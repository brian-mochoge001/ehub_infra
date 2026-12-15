package handlers

import (
	"net/http"

	walletpb "ehub/proto/wallet"

	"github.com/gin-gonic/gin"
)

// WalletBalance returns the caller's wallet balance.
func (g *Gateway) WalletBalance(c *gin.Context) {
	resp, err := g.clients.Wallet.GetBalance(c.Request.Context(), &walletpb.GetBalanceRequest{
		UserId: userID(c),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}

// CreateWallet provisions a wallet for the caller.
func (g *Gateway) CreateWallet(c *gin.Context) {
	var req walletpb.CreateWalletRequest
	if !bindProto(c, &req) {
		return
	}
	req.UserId = userID(c)
	resp, err := g.clients.Wallet.CreateWallet(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusCreated, resp)
}

// WalletTopUp starts an M-Pesa top-up (STK Push) for the caller. The idempotency
// key may be supplied in the body or the Idempotency-Key header.
func (g *Gateway) WalletTopUp(c *gin.Context) {
	var req walletpb.InitTopUpRequest
	if !bindProto(c, &req) {
		return
	}
	req.UserId = userID(c)
	if req.GetIdempotencyKey() == "" {
		req.IdempotencyKey = c.GetHeader("Idempotency-Key")
	}
	if req.GetPhoneNumber() == "" || req.GetAmount() <= 0 {
		writeProblem(c, http.StatusBadRequest, "phone_number and a positive amount are required")
		return
	}
	resp, err := g.clients.Wallet.InitTopUp(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusAccepted, resp)
}

// WalletPayout starts an M-Pesa payout (B2C) for the caller.
func (g *Gateway) WalletPayout(c *gin.Context) {
	var req walletpb.RequestPayoutRequest
	if !bindProto(c, &req) {
		return
	}
	req.UserId = userID(c)
	if req.GetIdempotencyKey() == "" {
		req.IdempotencyKey = c.GetHeader("Idempotency-Key")
	}
	if req.GetPhoneNumber() == "" || req.GetAmount() <= 0 {
		writeProblem(c, http.StatusBadRequest, "phone_number and a positive amount are required")
		return
	}
	resp, err := g.clients.Wallet.RequestPayout(c.Request.Context(), &req)
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusAccepted, resp)
}

// WalletTransactions lists the caller's recent transactions.
func (g *Gateway) WalletTransactions(c *gin.Context) {
	resp, err := g.clients.Wallet.ListTransactions(c.Request.Context(), &walletpb.ListTransactionsRequest{
		UserId: userID(c),
		Limit:  int32(parseInt(c.Query("limit"), 50)),
		Offset: int32(parseInt(c.Query("offset"), 0)),
	})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	writeProto(c, http.StatusOK, resp)
}
