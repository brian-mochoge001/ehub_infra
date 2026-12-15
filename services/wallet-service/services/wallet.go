package services

import (
	"context"
	"errors"

	"ehub/wallet/db"
)

type WalletService struct {
	store *db.PostgresStore
}

func NewWalletService(store *db.PostgresStore) *WalletService { return &WalletService{store: store} }

func (s *WalletService) CreateWallet(ctx context.Context, userID, walletType, currency string) (*db.WalletAccount, error) {
	if userID == "" {
		return nil, errors.New("user_id is required")
	}
	return s.store.CreateAccount(ctx, userID, walletType, currency)
}

func (s *WalletService) GetAccount(ctx context.Context, userID string) (*db.WalletAccount, error) {
	return s.store.GetAccount(ctx, userID)
}

func (s *WalletService) Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (*db.DebitResult, error) {
	minor, err := db.ToMinor(amount)
	if err != nil {
		return nil, err
	}
	return s.store.Debit(ctx, userID, minor, currency, source, reference, idempotencyKey)
}

func (s *WalletService) CreatePending(ctx context.Context, userID, operation, phone, idempotencyKey string, amount float64) (*db.Transaction, bool, error) {
	minor, err := db.ToMinor(amount)
	if err != nil {
		return nil, false, err
	}
	if (operation == db.TransactionOperationTopup || operation == db.TransactionOperationPayout) && minor%100 != 0 {
		return nil, false, errors.New("M-Pesa amount must be a whole number of KES")
	}
	phone, err = db.NormalizePhone(phone)
	if err != nil {
		return nil, false, err
	}
	return s.store.CreatePending(ctx, userID, operation, phone, idempotencyKey, minor)
}

func (s *WalletService) SetProviderIDs(ctx context.Context, transactionID, providerReference, conversationID string) error {
	return s.store.SetProviderIDs(ctx, transactionID, providerReference, conversationID)
}

func (s *WalletService) FailInitiation(ctx context.Context, transactionID, reason string) error {
	return s.store.FailInitiation(ctx, transactionID, reason)
}

func (s *WalletService) ApplySTKResult(ctx context.Context, checkoutID, eventID string, amountMinor int64, success bool, receipt string, payload any) error {
	return s.store.ApplySTKResult(ctx, checkoutID, eventID, amountMinor, success, receipt, payload)
}

func (s *WalletService) ApplyB2CResult(ctx context.Context, conversationID, eventID string, success bool, receipt string, payload any) error {
	return s.store.ApplyB2CResult(ctx, conversationID, eventID, success, receipt, payload)
}

func (s *WalletService) RecordB2CTimeout(ctx context.Context, conversationID string, payload any) error {
	return s.store.RecordB2CTimeout(ctx, conversationID, payload)
}

func (s *WalletService) Transactions(ctx context.Context, userID string, limit, offset int) ([]db.Transaction, error) {
	account, err := s.store.GetAccount(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.store.ListTransactions(ctx, account.ID, limit, offset)
}
