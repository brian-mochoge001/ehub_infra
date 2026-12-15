package db

import "time"

const (
	WalletTypeCustomer   = "customer"
	WalletTypeMerchant   = "merchant"
	WalletTypeDriver     = "driver"
	WalletTypePlatform   = "platform"
	WalletTypeSettlement = "settlement"
)

const (
	TransactionStatusPending   = "pending"
	TransactionStatusCompleted = "completed"
	TransactionStatusFailed    = "failed"
	TransactionStatusReversed  = "reversed"
	TransactionStatusRefunded  = "refunded"
	TransactionStatusDisputed  = "disputed"
	TransactionStatusCancelled = "cancelled"
)

const (
	TransactionOperationCredit   = "credit"
	TransactionOperationDebit    = "debit"
	TransactionOperationTransfer = "transfer"
	TransactionOperationRefund   = "refund"
	TransactionOperationTopup    = "topup"
	TransactionOperationPayout   = "payout"
	TransactionOperationFee      = "fee"
)

const (
	LedgerEntryTypeCredit   = "credit"
	LedgerEntryTypeDebit    = "debit"
	LedgerEntryTypeHold     = "hold"
	LedgerEntryTypeRelease  = "release"
	LedgerEntryTypeFee      = "fee"
	LedgerEntryTypeRefund   = "refund"
	LedgerEntryTypeReversal = "reversal"
)

type WalletAccount struct {
	ID               string    `json:"id"`
	UserID           string    `json:"user_id"`
	WalletType       string    `json:"wallet_type"`
	Currency         string    `json:"currency"`
	Status           string    `json:"status"`
	AvailableBalance float64   `json:"available_balance"`
	ReservedBalance  float64   `json:"reserved_balance"`
	PendingBalance   float64   `json:"pending_balance"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type Transaction struct {
	ID                     string         `json:"id"`
	WalletID               string         `json:"wallet_id"`
	IdempotencyKey         string         `json:"idempotency_key"`
	Operation              string         `json:"operation"`
	Direction              string         `json:"direction"`
	Amount                 float64        `json:"amount"`
	Currency               string         `json:"currency"`
	Status                 string         `json:"status"`
	Source                 string         `json:"source"`
	Provider               string         `json:"provider,omitempty"`
	ReferenceID            string         `json:"reference_id,omitempty"`
	ProviderConversationID string         `json:"provider_conversation_id,omitempty"`
	Metadata               map[string]any `json:"metadata,omitempty"`
	CreatedAt              time.Time      `json:"created_at"`
	CompletedAt            *time.Time     `json:"completed_at,omitempty"`
}

// DebitResult is the outcome of a direct debit. Created is false when an
// identical idempotent request already completed and the stored transaction is
// returned instead of taking more money.
type DebitResult struct {
	Transaction      *Transaction
	AvailableBalance float64
	ReservedBalance  float64
	Created          bool
}

type LedgerEntry struct {
	ID            string         `json:"id"`
	TransactionID string         `json:"transaction_id"`
	WalletID      string         `json:"wallet_id"`
	EntryType     string         `json:"entry_type"`
	Amount        float64        `json:"amount"`
	BalanceAfter  float64        `json:"balance_after"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
}

type TopUpRequest struct {
	UserID         string  `json:"user_id" binding:"required"`
	PhoneNumber    string  `json:"phone_number" binding:"required"`
	Amount         float64 `json:"amount" binding:"required"`
	Currency       string  `json:"currency"`
	IdempotencyKey string  `json:"idempotency_key" binding:"required"`
}

type WithdrawalRequest struct {
	UserID         string  `json:"user_id" binding:"required"`
	PhoneNumber    string  `json:"phone_number" binding:"required"`
	Amount         float64 `json:"amount" binding:"required"`
	Currency       string  `json:"currency"`
	IdempotencyKey string  `json:"idempotency_key" binding:"required"`
}
