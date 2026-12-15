package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

var ErrWalletNotFound = errors.New("wallet not found")
var ErrInsufficientFunds = errors.New("insufficient funds")
var ErrWalletNotActive = errors.New("wallet account is not active")
var ErrCurrencyMismatch = errors.New("wallet currency does not match the payment currency")
var ErrIdempotencyConflict = errors.New("idempotency key was already used for a different request")

// PostgresStore owns atomic wallet and ledger updates.
type PostgresStore struct {
	DB *sql.DB
}

func NewPostgresStore(conn *sql.DB) *PostgresStore { return &PostgresStore{DB: conn} }

func ToMinor(amount float64) (int64, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		return 0, errors.New("amount must be a finite value greater than zero")
	}
	minor := math.Round(amount * 100)
	if minor <= 0 || math.Abs(amount*100-minor) > 0.000001 {
		return 0, errors.New("amount must have no more than two decimal places")
	}
	return int64(minor), nil
}

func FromMinor(amount int64) float64 { return float64(amount) / 100 }

func (s *PostgresStore) CreateAccount(ctx context.Context, userID, walletType, currency string) (*WalletAccount, error) {
	if walletType == "" {
		walletType = WalletTypeCustomer
	}
	if currency == "" {
		currency = "KES"
	}
	if len(currency) != 3 {
		return nil, errors.New("currency must be an ISO 4217 code")
	}
	id := uuid.NewString()
	row := s.DB.QueryRowContext(ctx, `
		INSERT INTO wallet_accounts (id, user_id, wallet_type, currency)
		VALUES ($1, $2, $3, upper($4))
		ON CONFLICT (user_id) DO UPDATE SET user_id = EXCLUDED.user_id
		RETURNING id, user_id, wallet_type, currency, status,
		          available_balance_minor, reserved_balance_minor, created_at, updated_at`, id, userID, walletType, currency)
	return scanAccount(row)
}

func (s *PostgresStore) GetAccount(ctx context.Context, userID string) (*WalletAccount, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, user_id, wallet_type, currency, status,
		available_balance_minor, reserved_balance_minor, created_at, updated_at
		FROM wallet_accounts WHERE user_id = $1`, userID)
	return scanAccount(row)
}

func scanAccount(row *sql.Row) (*WalletAccount, error) {
	var account WalletAccount
	var available, reserved int64
	if err := row.Scan(&account.ID, &account.UserID, &account.WalletType, &account.Currency, &account.Status,
		&available, &reserved, &account.CreatedAt, &account.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrWalletNotFound
		}
		return nil, err
	}
	account.AvailableBalance = FromMinor(available)
	account.ReservedBalance = FromMinor(reserved)
	return &account, nil
}

func (s *PostgresStore) ListTransactions(ctx context.Context, walletID string, limit, offset int) ([]Transaction, error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, wallet_id, idempotency_key, operation, amount_minor, currency,
		status, source, COALESCE(provider, ''), COALESCE(NULLIF(reference_id, ''), provider_reference, ''),
		COALESCE(provider_conversation_id, ''), created_at, completed_at
		FROM wallet_transactions WHERE wallet_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`, walletID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Transaction, 0)
	for rows.Next() {
		var item Transaction
		var minor int64
		if err := rows.Scan(&item.ID, &item.WalletID, &item.IdempotencyKey, &item.Operation, &minor, &item.Currency,
			&item.Status, &item.Source, &item.Provider, &item.ReferenceID, &item.ProviderConversationID, &item.CreatedAt, &item.CompletedAt); err != nil {
			return nil, err
		}
		item.Amount = FromMinor(minor)
		items = append(items, item)
	}
	return items, rows.Err()
}

// Debit moves money out of the available balance immediately. It is used by an
// internal checkout service (for example liquor-service) after the caller has
// supplied the end user's session token. Idempotency is keyed on the wallet plus
// idempotency_key; the source and reference are part of the replay check so one
// key cannot silently pay two different orders.
func (s *PostgresStore) Debit(ctx context.Context, userID string, amountMinor int64, currency, source, reference, idempotencyKey string) (*DebitResult, error) {
	userID = strings.TrimSpace(userID)
	source = strings.TrimSpace(source)
	reference = strings.TrimSpace(reference)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if userID == "" {
		return nil, errors.New("user_id is required")
	}
	if amountMinor <= 0 {
		return nil, errors.New("amount must be greater than zero")
	}
	if source == "" {
		return nil, errors.New("source is required")
	}
	if len(source) > 64 {
		return nil, errors.New("source is too long")
	}
	if len(reference) > 128 {
		return nil, errors.New("reference is too long")
	}
	if idempotencyKey == "" {
		return nil, errors.New("idempotency_key is required")
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var walletID, accountCurrency, walletStatus string
	var available, reserved int64
	err = tx.QueryRowContext(ctx, `SELECT id, currency, status,
		available_balance_minor, reserved_balance_minor
		FROM wallet_accounts WHERE user_id = $1 FOR UPDATE`, userID).
		Scan(&walletID, &accountCurrency, &walletStatus, &available, &reserved)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrWalletNotFound
	}
	if err != nil {
		return nil, err
	}
	accountCurrency = strings.ToUpper(strings.TrimSpace(accountCurrency))
	if walletStatus != "active" {
		return nil, ErrWalletNotActive
	}
	if currency != "" && currency != accountCurrency {
		return nil, ErrCurrencyMismatch
	}

	var existing Transaction
	var existingMinor int64
	err = tx.QueryRowContext(ctx, `SELECT id, wallet_id, idempotency_key, operation, amount_minor, currency,
		status, source, COALESCE(reference_id, ''), COALESCE(provider_conversation_id, ''),
		created_at, completed_at
		FROM wallet_transactions WHERE wallet_id = $1 AND idempotency_key = $2`, walletID, idempotencyKey).
		Scan(&existing.ID, &existing.WalletID, &existing.IdempotencyKey, &existing.Operation,
			&existingMinor, &existing.Currency, &existing.Status, &existing.Source,
			&existing.ReferenceID, &existing.ProviderConversationID, &existing.CreatedAt, &existing.CompletedAt)
	if err == nil {
		if existing.Operation != TransactionOperationDebit ||
			existingMinor != amountMinor ||
			strings.ToUpper(strings.TrimSpace(existing.Currency)) != accountCurrency ||
			existing.Source != source ||
			existing.ReferenceID != reference {
			return nil, ErrIdempotencyConflict
		}
		existing.Amount = FromMinor(existingMinor)
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return &DebitResult{
			Transaction:      &existing,
			AvailableBalance: FromMinor(available),
			ReservedBalance:  FromMinor(reserved),
			Created:          false,
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if available < amountMinor {
		return nil, ErrInsufficientFunds
	}

	newAvailable := available - amountMinor
	if _, err := tx.ExecContext(ctx, `UPDATE wallet_accounts
		SET available_balance_minor = $2, updated_at = now()
		WHERE id = $1`, walletID, newAvailable); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	id := uuid.NewString()
	_, err = tx.ExecContext(ctx, `INSERT INTO wallet_transactions
		(id, wallet_id, idempotency_key, operation, amount_minor, currency, status,
		 source, reference_id, completed_at)
		VALUES ($1, $2, $3, 'debit', $4, $5, 'completed', $6, $7, $8)`,
		id, walletID, idempotencyKey, amountMinor, accountCurrency, source, reference, now)
	if err != nil {
		if pgErr, ok := err.(*pq.Error); ok && pgErr.Code == "23505" {
			return nil, ErrIdempotencyConflict
		}
		return nil, err
	}
	if err := insertDirectDebitLedger(ctx, tx, id, walletID, amountMinor, newAvailable, reserved); err != nil {
		return nil, err
	}

	completedAt := now
	result := &Transaction{
		ID:             id,
		WalletID:       walletID,
		IdempotencyKey: idempotencyKey,
		Operation:      TransactionOperationDebit,
		Direction:      "debit",
		Amount:         FromMinor(amountMinor),
		Currency:       accountCurrency,
		Status:         TransactionStatusCompleted,
		Source:         source,
		ReferenceID:    reference,
		CreatedAt:      now,
		CompletedAt:    &completedAt,
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &DebitResult{
		Transaction:      result,
		AvailableBalance: FromMinor(newAvailable),
		ReservedBalance:  FromMinor(reserved),
		Created:          true,
	}, nil
}

func (s *PostgresStore) CreatePending(ctx context.Context, userID, operation, phone, idempotencyKey string, amountMinor int64) (*Transaction, bool, error) {
	if idempotencyKey == "" {
		return nil, false, errors.New("idempotency_key is required")
	}
	if operation != TransactionOperationTopup && operation != TransactionOperationPayout {
		return nil, false, errors.New("unsupported operation")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var walletID, currency string
	var available, reserved int64
	err = tx.QueryRowContext(ctx, `SELECT id, currency, available_balance_minor, reserved_balance_minor
		FROM wallet_accounts WHERE user_id = $1 AND status = 'active' FOR UPDATE`, userID).
		Scan(&walletID, &currency, &available, &reserved)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrWalletNotFound
	}
	if err != nil {
		return nil, false, err
	}

	var existing Transaction
	var existingMinor int64
	var existingPhone string
	err = tx.QueryRowContext(ctx, `SELECT id, wallet_id, idempotency_key, operation, amount_minor, currency,
		status, source, COALESCE(provider, ''), COALESCE(provider_reference, ''), COALESCE(phone_number, ''),
		COALESCE(provider_conversation_id, ''), created_at, completed_at
		FROM wallet_transactions WHERE wallet_id = $1 AND idempotency_key = $2`, walletID, idempotencyKey).
		Scan(&existing.ID, &existing.WalletID, &existing.IdempotencyKey, &existing.Operation, &existingMinor, &existing.Currency,
			&existing.Status, &existing.Source, &existing.Provider, &existing.ReferenceID, &existingPhone, &existing.ProviderConversationID, &existing.CreatedAt, &existing.CompletedAt)
	if err == nil {
		if existing.Operation != operation || existingMinor != amountMinor || existingPhone != phone {
			return nil, false, ErrIdempotencyConflict
		}
		existing.Amount = FromMinor(existingMinor)
		if err := tx.Commit(); err != nil {
			return nil, false, err
		}
		return &existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	if operation == TransactionOperationPayout && available < amountMinor {
		return nil, false, ErrInsufficientFunds
	}

	id := uuid.NewString()
	status := TransactionStatusPending
	if operation == TransactionOperationPayout {
		available -= amountMinor
		reserved += amountMinor
		if _, err := tx.ExecContext(ctx, `UPDATE wallet_accounts SET available_balance_minor = $2,
			reserved_balance_minor = $3, updated_at = now() WHERE id = $1`, walletID, available, reserved); err != nil {
			return nil, false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO wallet_transactions
		(id, wallet_id, idempotency_key, operation, amount_minor, currency, status, source, provider, phone_number)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'daraja', 'daraja', $8)`, id, walletID, idempotencyKey, operation, amountMinor, currency, status, phone); err != nil {
		if pgErr, ok := err.(*pq.Error); ok && pgErr.Code == "23505" {
			return nil, false, ErrIdempotencyConflict
		}
		return nil, false, err
	}
	if operation == TransactionOperationPayout {
		if err := insertLedger(ctx, tx, id, walletID, LedgerEntryTypeHold, amountMinor, -amountMinor, amountMinor, available, reserved); err != nil {
			return nil, false, err
		}
	}
	var result Transaction
	result.ID, result.WalletID, result.IdempotencyKey = id, walletID, idempotencyKey
	result.Operation, result.Amount, result.Currency, result.Status, result.Source = operation, FromMinor(amountMinor), currency, status, "daraja"
	result.CreatedAt = time.Now().UTC()
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return &result, true, nil
}

func (s *PostgresStore) SetProviderIDs(ctx context.Context, transactionID, providerReference, conversationID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE wallet_transactions SET provider_reference = NULLIF($2, ''),
		provider_conversation_id = NULLIF($3, '') WHERE id = $1`, transactionID, providerReference, conversationID)
	return err
}

func (s *PostgresStore) FailInitiation(ctx context.Context, transactionID, reason string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var walletID string
	var amount int64
	var status, operation string
	var available, reserved int64
	err = tx.QueryRowContext(ctx, `SELECT t.wallet_id, t.amount_minor, t.status, t.operation,
		w.available_balance_minor, w.reserved_balance_minor
		FROM wallet_transactions t JOIN wallet_accounts w ON w.id = t.wallet_id
		WHERE t.id = $1 FOR UPDATE OF t, w`, transactionID).
		Scan(&walletID, &amount, &status, &operation, &available, &reserved)
	if err != nil {
		return err
	}
	if status != TransactionStatusPending {
		return tx.Commit()
	}
	if operation == TransactionOperationPayout {
		available += amount
		reserved -= amount
		if _, err := tx.ExecContext(ctx, `UPDATE wallet_accounts SET available_balance_minor = $2,
			reserved_balance_minor = $3, updated_at = now() WHERE id = $1`, walletID, available, reserved); err != nil {
			return err
		}
		if err := insertLedger(ctx, tx, transactionID, walletID, LedgerEntryTypeRelease, amount, amount, -amount, available, reserved); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE wallet_transactions SET status = 'failed', failure_reason = $2 WHERE id = $1`, transactionID, reason); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) ApplySTKResult(ctx context.Context, checkoutID, eventID string, amountMinor int64, success bool, receipt string, payload any) error {
	return s.applyProviderResult(ctx, "daraja_stk", checkoutID, eventID, amountMinor, success, receipt, payload)
}

func (s *PostgresStore) ApplyB2CResult(ctx context.Context, conversationID, eventID string, success bool, receipt string, payload any) error {
	return s.applyProviderResult(ctx, "daraja_b2c", conversationID, eventID, 0, success, receipt, payload)
}

func (s *PostgresStore) RecordB2CTimeout(ctx context.Context, conversationID string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO wallet_provider_events (id, provider, provider_event_id, transaction_id, payload)
		SELECT $1, 'daraja_b2c_timeout', $2, id, $3::jsonb FROM wallet_transactions
		WHERE provider = 'daraja' AND provider_conversation_id = $2
		ON CONFLICT (provider, provider_event_id) DO NOTHING`, uuid.NewString(), conversationID, string(raw))
	return err
}

func (s *PostgresStore) applyProviderResult(ctx context.Context, provider, providerRef, eventID string, callbackAmount int64, success bool, receipt string, payload any) error {
	if providerRef == "" || eventID == "" {
		return errors.New("provider reference and event id are required")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO wallet_provider_events (id, provider, provider_event_id, payload)
		VALUES ($1, $2, $3, $4::jsonb) ON CONFLICT (provider, provider_event_id) DO NOTHING`, uuid.NewString(), provider, eventID, string(raw))
	if err != nil {
		return err
	}
	var transactionID, operation, status, walletID string
	var amount, available, reserved int64
	err = tx.QueryRowContext(ctx, `SELECT t.id, t.operation, t.status, t.wallet_id, t.amount_minor,
		w.available_balance_minor, w.reserved_balance_minor
		FROM wallet_transactions t JOIN wallet_accounts w ON w.id = t.wallet_id
		WHERE t.provider = 'daraja' AND ((t.operation = 'topup' AND t.provider_reference = $1)
		OR (t.operation = 'payout' AND t.provider_conversation_id = $1)) FOR UPDATE OF t, w`, providerRef).
		Scan(&transactionID, &operation, &status, &walletID, &amount, &available, &reserved)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("no pending wallet transaction matches callback")
	}
	if err != nil {
		return err
	}
	if provider == "daraja_stk" && success && callbackAmount != amount {
		return errors.New("callback amount does not match pending wallet transaction")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE wallet_provider_events SET transaction_id = $2 WHERE provider = $1 AND provider_event_id = $3`, provider, transactionID, eventID); err != nil {
		return err
	}
	if status != TransactionStatusPending {
		return tx.Commit()
	}
	if operation == TransactionOperationTopup && success {
		available += amount
		if _, err := tx.ExecContext(ctx, `UPDATE wallet_accounts SET available_balance_minor = $2, updated_at = now() WHERE id = $1`, walletID, available); err != nil {
			return err
		}
		if err := insertLedger(ctx, tx, transactionID, walletID, LedgerEntryTypeCredit, amount, amount, 0, available, reserved); err != nil {
			return err
		}
	}
	if operation == TransactionOperationPayout {
		reserved -= amount
		if !success {
			available += amount
		}
		if _, err := tx.ExecContext(ctx, `UPDATE wallet_accounts SET available_balance_minor = $2,
			reserved_balance_minor = $3, updated_at = now() WHERE id = $1`, walletID, available, reserved); err != nil {
			return err
		}
		entryType, deltaAvailable := LedgerEntryTypeDebit, int64(0)
		if !success {
			entryType, deltaAvailable = LedgerEntryTypeRelease, amount
		}
		if err := insertLedger(ctx, tx, transactionID, walletID, entryType, amount, deltaAvailable, -amount, available, reserved); err != nil {
			return err
		}
	}
	newStatus := TransactionStatusFailed
	completedAt := time.Now().UTC()
	if success {
		newStatus = TransactionStatusCompleted
	}
	if _, err := tx.ExecContext(ctx, `UPDATE wallet_transactions SET status = $2, provider_receipt = NULLIF($3, ''),
		failure_reason = CASE WHEN $2 = 'failed' THEN 'provider reported failure' ELSE NULL END, completed_at = $4 WHERE id = $1`,
		transactionID, newStatus, receipt, completedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func insertLedger(ctx context.Context, tx *sql.Tx, transactionID, walletID, entryType string,
	amount, availableDelta, reservedDelta, availableAfter, reservedAfter int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO wallet_ledger_entries
		(id, transaction_id, wallet_id, entry_type, amount_minor, available_delta_minor, reserved_delta_minor,
		 available_after_minor, reserved_after_minor)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, uuid.NewString(), transactionID, walletID,
		entryType, amount, availableDelta, reservedDelta, availableAfter, reservedAfter)
	if err != nil {
		return err
	}
	firstAccount, firstSide, secondAccount, secondSide := "", "", "", ""
	firstWallet, secondWallet := any(nil), any(nil)
	switch entryType {
	case LedgerEntryTypeCredit:
		firstAccount, firstSide = "mpesa_clearing", "debit"
		secondAccount, secondSide, secondWallet = "wallet_available", "credit", walletID
	case LedgerEntryTypeHold:
		firstAccount, firstSide, firstWallet = "wallet_available", "debit", walletID
		secondAccount, secondSide, secondWallet = "wallet_reserved", "credit", walletID
	case LedgerEntryTypeRelease:
		firstAccount, firstSide, firstWallet = "wallet_reserved", "debit", walletID
		secondAccount, secondSide, secondWallet = "wallet_available", "credit", walletID
	case LedgerEntryTypeDebit:
		firstAccount, firstSide, firstWallet = "wallet_reserved", "debit", walletID
		secondAccount, secondSide = "mpesa_clearing", "credit"
	default:
		return fmt.Errorf("unsupported journal entry type %q", entryType)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO wallet_journal_lines
		(id, transaction_id, wallet_id, account_code, side, amount_minor)
		VALUES ($1, $2, $3, $4, $5, $6), ($7, $2, $8, $9, $10, $6)`,
		uuid.NewString(), transactionID, firstWallet, firstAccount, firstSide, amount,
		uuid.NewString(), secondWallet, secondAccount, secondSide)
	return err
}

// insertDirectDebitLedger records a completed debit from the user's available
// balance into the platform order-clearing account. Settlement to a merchant is
// a separate future step; keeping the counter-account explicit prevents the
// order payment from appearing as an M-Pesa payout.
func insertDirectDebitLedger(ctx context.Context, tx *sql.Tx, transactionID, walletID string, amount, availableAfter, reservedAfter int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO wallet_ledger_entries
		(id, transaction_id, wallet_id, entry_type, amount_minor, available_delta_minor,
		 reserved_delta_minor, available_after_minor, reserved_after_minor)
		VALUES ($1, $2, $3, 'debit', $4, $5, 0, $6, $7)`,
		uuid.NewString(), transactionID, walletID, amount, -amount, availableAfter, reservedAfter)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO wallet_journal_lines
		(id, transaction_id, wallet_id, account_code, side, amount_minor)
		VALUES ($1, $2, $3, 'wallet_available', 'debit', $4),
		       ($5, $2, NULL, 'order_clearing', 'credit', $4)`,
		uuid.NewString(), transactionID, walletID, amount, uuid.NewString())
	return err
}

func ValidatePhone(phone string) error {
	_, err := NormalizePhone(phone)
	return err
}

func NormalizePhone(phone string) (string, error) {
	clean := strings.ReplaceAll(strings.ReplaceAll(phone, "+", ""), " ", "")
	if len(clean) != 12 || (!strings.HasPrefix(clean, "2547") && !strings.HasPrefix(clean, "2541")) {
		return "", fmt.Errorf("phone_number must use Kenyan international format 2547XXXXXXXX or 2541XXXXXXXX")
	}
	for _, r := range clean {
		if r < '0' || r > '9' {
			return "", errors.New("phone_number must contain digits only")
		}
	}
	return clean, nil
}
