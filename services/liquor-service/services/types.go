package services

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
)

var (
	ErrInvalidInput        = errors.New("invalid liquor request")
	ErrNotFound            = errors.New("liquor record not found")
	ErrKYCRequired         = errors.New("liquor ordering requires an approved national ID verification")
	ErrKYCUnavailable      = errors.New("identity verification is unavailable")
	ErrRecipientMismatch   = errors.New("the recipient must be the verified account holder")
	ErrStoreUnavailable    = errors.New("liquor store is not active")
	ErrOutOfStock          = errors.New("one or more products are out of stock")
	ErrOrderNotCancellable = errors.New("order can only be cancelled while pending payment")
	ErrOrderNotPayable     = errors.New("order is not payable")
	ErrOrderExpired        = errors.New("the order payment window has expired")
	ErrPaymentUnavailable  = errors.New("wallet payment is unavailable")
	ErrInsufficientFunds   = errors.New("insufficient wallet funds")
	ErrPaymentRejected     = errors.New("wallet payment was rejected")
	ErrDispatchUnavailable = errors.New("dispatch handoff is unavailable")
)

const (
	OrderStatusPendingPayment = "pending_payment"
	OrderStatusPaid           = "paid"
	OrderStatusCancelled      = "cancelled"
	OrderStatusExpired        = "expired"

	PaymentStatusUnpaid = "unpaid"
	PaymentStatusPaid   = "paid"

	ProductStatusDraft    = "draft"
	ProductStatusActive   = "active"
	ProductStatusArchived = "archived"

	StoreStatusDraft     = "draft"
	StoreStatusActive    = "active"
	StoreStatusSuspended = "suspended"
	StoreStatusClosed    = "closed"
)

// RecipientMatches requires the delivery name to be the same set of name
// tokens as the approved ID holder. It is order-insensitive and ignores case
// and punctuation, but it does not accept a subset such as "John" for
// "John Peter Doe". The app pre-fills the verified name; API clients must send
// that same name.
func RecipientMatches(verifiedName, recipientName string) bool {
	verified := nameTokens(verifiedName)
	recipient := nameTokens(recipientName)
	if len(verified) == 0 || len(recipient) == 0 || len(verified) != len(recipient) {
		return false
	}
	counts := make(map[string]int, len(verified))
	for _, token := range verified {
		counts[token]++
	}
	for _, token := range recipient {
		if counts[token] == 0 {
			return false
		}
		counts[token]--
	}
	return true
}

func nameTokens(value string) []string {
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, value)
	return strings.Fields(normalized)
}

type Category struct {
	ID        string
	Slug      string
	Name      string
	GroupName string
	SortOrder int
}

type Store struct {
	ID          string
	MerchantID  string
	Name        string
	Description string
	Address     string
	City        string
	Phone       string
	Latitude    *float64
	Longitude   *float64
	ImageURL    string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Product struct {
	ID            string
	StoreID       string
	CategoryID    string
	CategorySlug  string
	Name          string
	Brand         string
	Description   string
	VolumeML      int
	ABV           *float64
	PriceKes      float64
	Currency      string
	StockQuantity int
	ImageURL      string
	Status        string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type OrderItem struct {
	ProductID    string
	Name         string
	Brand        string
	UnitPriceKes float64
	Quantity     int
	LineTotalKes float64
}

type Order struct {
	ID                     string
	UserID                 string
	StoreID                string
	StoreName              string
	Status                 string
	PaymentStatus          string
	SubtotalKes            float64
	DeliveryFeeKes         float64
	TotalKes               float64
	Currency               string
	RecipientName          string
	RecipientPhone         string
	AddressLine            string
	City                   string
	Latitude               *float64
	Longitude              *float64
	Notes                  string
	IdentityVerificationID string
	CancelReason           string
	Items                  []OrderItem
	PaymentTransactionID   string
	PaidAt                 *time.Time
	DispatchStatus         string
	DispatchDeliveryID     string
	ExpiresAt              time.Time
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// PaymentSource is implemented by walletclient. It takes the end user's session
// token from the request context and returns the wallet transaction id.
type PaymentSource interface {
	Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (string, error)
}

type DispatchSource interface {
	RequestDelivery(ctx context.Context, userID string, order DispatchOrder) (DispatchResult, error)
}

type DispatchOrder struct {
	OrderID       string
	MerchantID    string
	MerchantName  string
	RecipientName string
	TotalAmount   float64
	Currency      string
	Pickup        Coordinates
	Dropoff       Coordinates
}

type DispatchResult struct {
	DeliveryID string
	Status     string
}

type Coordinates struct {
	Latitude  float64
	Longitude float64
}

type OrderLineInput struct {
	ProductID string
	Quantity  int
}

type CreateOrderInput struct {
	StoreID        string
	Items          []OrderLineInput
	RecipientName  string
	RecipientPhone string
	AddressLine    string
	City           string
	Latitude       *float64
	Longitude      *float64
	Notes          string
}

type CreateStoreInput struct {
	MerchantID  string
	Name        string
	Description string
	Address     string
	City        string
	Phone       string
	Latitude    *float64
	Longitude   *float64
	ImageURL    string
}

type CreateProductInput struct {
	StoreID       string
	CategorySlug  string
	Name          string
	Brand         string
	Description   string
	VolumeML      int
	ABV           *float64
	PriceKes      float64
	StockQuantity int
	ImageURL      string
	Status        string
}

type UpdateStockInput struct {
	ProductID     string
	StockQuantity int
	Status        string
}

type Eligibility struct {
	Eligible         bool
	Status           string
	Reason           string
	VerificationID   string
	VerifiedFullName string
}
