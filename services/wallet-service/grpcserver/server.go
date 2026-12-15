// Package grpcserver exposes the wallet-service over gRPC. It delegates to the
// same WalletService and handler core methods used by the HTTP API.
package grpcserver

import (
	"context"
	"errors"
	"strings"
	"time"

	"ehub/platform/auth"
	walletpb "ehub/proto/wallet"
	"ehub/wallet/db"
	"ehub/wallet/handlers"
	"ehub/wallet/services"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// authenticatedUserID returns the caller's user id from the request context. A
// user_id supplied in the payload must match, so callers cannot act on behalf of
// another user.
func authenticatedUserID(ctx context.Context, requested string) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "missing authenticated user")
	}
	if requested != "" && requested != userID {
		return "", status.Error(codes.PermissionDenied, "cannot act on behalf of another user")
	}
	return userID, nil
}

type Server struct {
	walletpb.UnimplementedWalletServiceServer
	walletService *services.WalletService
	handler       *handlers.WalletHandler
}

func New(walletService *services.WalletService, handler *handlers.WalletHandler) *Server {
	return &Server{walletService: walletService, handler: handler}
}

func (s *Server) CreateWallet(ctx context.Context, req *walletpb.CreateWalletRequest) (*walletpb.CreateWalletResponse, error) {
	userID, err := authenticatedUserID(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	walletType := req.GetWalletType()
	if walletType == "" {
		walletType = db.WalletTypeCustomer
	}
	currency := req.GetCurrency()
	if currency == "" {
		currency = "KES"
	}
	account, err := s.walletService.CreateWallet(ctx, userID, walletType, currency)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return &walletpb.CreateWalletResponse{Account: toAccount(account)}, nil
}

func (s *Server) GetBalance(ctx context.Context, req *walletpb.GetBalanceRequest) (*walletpb.GetBalanceResponse, error) {
	userID, err := authenticatedUserID(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	account, err := s.walletService.GetAccount(ctx, userID)
	if err != nil {
		return nil, status.Error(codes.NotFound, "wallet account not found")
	}
	return &walletpb.GetBalanceResponse{
		UserId:           account.UserID,
		Currency:         account.Currency,
		AvailableBalance: account.AvailableBalance,
		ReservedBalance:  account.ReservedBalance,
	}, nil
}

func (s *Server) Debit(ctx context.Context, req *walletpb.DebitRequest) (*walletpb.DebitResponse, error) {
	userID, err := authenticatedUserID(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.GetSource()) == "" || strings.TrimSpace(req.GetIdempotencyKey()) == "" {
		return nil, status.Error(codes.InvalidArgument, "source and idempotency_key are required")
	}
	if len(strings.TrimSpace(req.GetSource())) > 64 || len(strings.TrimSpace(req.GetReference())) > 128 {
		return nil, status.Error(codes.InvalidArgument, "source or reference is too long")
	}
	if _, err := db.ToMinor(req.GetAmount()); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	result, err := s.walletService.Debit(ctx, userID, req.GetAmount(), req.GetCurrency(),
		req.GetSource(), req.GetReference(), req.GetIdempotencyKey())
	if err != nil {
		return nil, debitStatus(err)
	}
	return &walletpb.DebitResponse{
		Transaction:      toTransaction(result.Transaction),
		AvailableBalance: result.AvailableBalance,
		ReservedBalance:  result.ReservedBalance,
		Created:          result.Created,
	}, nil
}

func (s *Server) InitTopUp(ctx context.Context, req *walletpb.InitTopUpRequest) (*walletpb.InitTopUpResponse, error) {
	userID, err := authenticatedUserID(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if req.GetPhoneNumber() == "" || req.GetIdempotencyKey() == "" {
		return nil, status.Error(codes.InvalidArgument, "phone_number and idempotency_key are required")
	}
	tx, _, err := s.handler.InitTopUpCore(ctx, userID, req.GetPhoneNumber(), req.GetAmount(), req.GetIdempotencyKey())
	if err != nil {
		return nil, coreStatus(err)
	}
	return &walletpb.InitTopUpResponse{Transaction: toTransaction(tx)}, nil
}

func (s *Server) RequestPayout(ctx context.Context, req *walletpb.RequestPayoutRequest) (*walletpb.RequestPayoutResponse, error) {
	userID, err := authenticatedUserID(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if req.GetPhoneNumber() == "" || req.GetIdempotencyKey() == "" {
		return nil, status.Error(codes.InvalidArgument, "phone_number and idempotency_key are required")
	}
	tx, _, err := s.handler.RequestPayoutCore(ctx, userID, req.GetPhoneNumber(), req.GetAmount(), req.GetIdempotencyKey())
	if err != nil {
		return nil, coreStatus(err)
	}
	return &walletpb.RequestPayoutResponse{Transaction: toTransaction(tx)}, nil
}

func (s *Server) ListTransactions(ctx context.Context, req *walletpb.ListTransactionsRequest) (*walletpb.ListTransactionsResponse, error) {
	userID, err := authenticatedUserID(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 50
	}
	offset := int(req.GetOffset())
	if offset < 0 {
		offset = 0
	}
	txs, err := s.walletService.Transactions(ctx, userID, limit, offset)
	if err != nil {
		return nil, status.Error(codes.NotFound, "wallet account not found")
	}
	items := make([]*walletpb.Transaction, 0, len(txs))
	for i := range txs {
		items = append(items, toTransaction(&txs[i]))
	}
	return &walletpb.ListTransactionsResponse{Transactions: items}, nil
}

func coreStatus(err error) error {
	switch {
	case errors.Is(err, handlers.ErrBadRequest):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, db.ErrInsufficientFunds):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, handlers.ErrProviderFailure):
		return status.Error(codes.Unavailable, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}

func debitStatus(err error) error {
	switch {
	case errors.Is(err, db.ErrInsufficientFunds),
		errors.Is(err, db.ErrWalletNotFound),
		errors.Is(err, db.ErrWalletNotActive),
		errors.Is(err, db.ErrCurrencyMismatch):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, db.ErrIdempotencyConflict):
		return status.Error(codes.AlreadyExists, err.Error())
	default:
		return status.Error(codes.Internal, "wallet debit failed")
	}
}

func toAccount(a *db.WalletAccount) *walletpb.WalletAccount {
	if a == nil {
		return nil
	}
	return &walletpb.WalletAccount{
		Id:               a.ID,
		UserId:           a.UserID,
		WalletType:       a.WalletType,
		Currency:         a.Currency,
		Status:           a.Status,
		AvailableBalance: a.AvailableBalance,
		ReservedBalance:  a.ReservedBalance,
		PendingBalance:   a.PendingBalance,
	}
}

func toTransaction(t *db.Transaction) *walletpb.Transaction {
	if t == nil {
		return nil
	}
	return &walletpb.Transaction{
		Id:                     t.ID,
		WalletId:               t.WalletID,
		IdempotencyKey:         t.IdempotencyKey,
		Operation:              t.Operation,
		Direction:              t.Direction,
		Amount:                 t.Amount,
		Currency:               t.Currency,
		Status:                 t.Status,
		Source:                 t.Source,
		Provider:               t.Provider,
		ReferenceId:            t.ReferenceID,
		ProviderConversationId: t.ProviderConversationID,
		CreatedAt:              t.CreatedAt.UTC().Format(time.RFC3339),
	}
}
