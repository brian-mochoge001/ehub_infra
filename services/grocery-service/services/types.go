package services

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
)

var (
	ErrInvalidInput        = errors.New("invalid grocery request")
	ErrNotFound            = errors.New("grocery record not found")
	ErrStoreUnavailable    = errors.New("grocery store is unavailable")
	ErrOutOfStock          = errors.New("grocery product is unavailable or out of stock")
	ErrOrderNotCancellable = errors.New("grocery order cannot be cancelled")
	ErrOrderNotPayable     = errors.New("grocery order cannot be paid")
	ErrOrderExpired        = errors.New("grocery order payment window expired")
	ErrPaymentUnavailable  = errors.New("grocery wallet payment is unavailable")
	ErrInsufficientFunds   = errors.New("insufficient wallet funds")
	ErrPaymentRejected     = errors.New("grocery wallet payment was rejected")
)

const (
	OrderStatusPendingPayment = "pending_payment"
	OrderStatusPaid           = "paid"
	OrderStatusCancelled      = "cancelled"
	OrderStatusExpired        = "expired"
	PaymentStatusUnpaid       = "unpaid"
	PaymentStatusPaid         = "paid"
)

type Store struct {
	ID          string    `json:"id"`
	MerchantID  string    `json:"merchant_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Address     string    `json:"address"`
	City        string    `json:"city"`
	Latitude    float64   `json:"latitude"`
	Longitude   float64   `json:"longitude"`
	HasLocation bool      `json:"has_location"`
	LogoURL     string    `json:"logo_url"`
	BannerURL   string    `json:"banner_url"`
	Rating      float64   `json:"rating"`
	ReviewCount int       `json:"review_count"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Product struct {
	ID            string    `json:"id"`
	BusinessID    string    `json:"business_id"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	Price         float64   `json:"price"`
	Currency      string    `json:"currency"`
	ImageURL      string    `json:"image_url"`
	Unit          string    `json:"unit"`
	StockQuantity int       `json:"stock_quantity"`
	Category      string    `json:"category"`
	IsAvailable   bool      `json:"is_available"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type StoreInput struct {
	MerchantID  string
	Name        string
	Description string
	Address     string
	City        string
	Latitude    float64
	Longitude   float64
	HasLocation bool
	LogoURL     string
	BannerURL   string
}

type ProductInput struct {
	BusinessID    string
	Name          string
	Description   string
	Price         float64
	Currency      string
	ImageURL      string
	Unit          string
	StockQuantity int
	Category      string
	IsAvailable   bool
}

type OrderItem struct {
	ProductID string  `json:"product_id"`
	Name      string  `json:"name"`
	UnitPrice float64 `json:"unit_price"`
	Quantity  int     `json:"quantity"`
	LineTotal float64 `json:"line_total"`
}

type Order struct {
	ID                   string      `json:"id"`
	UserID               string      `json:"user_id"`
	StoreID              string      `json:"store_id"`
	StoreName            string      `json:"store_name"`
	Status               string      `json:"status"`
	PaymentStatus        string      `json:"payment_status"`
	Subtotal             float64     `json:"subtotal"`
	DeliveryFee          float64     `json:"delivery_fee"`
	Total                float64     `json:"total"`
	Currency             string      `json:"currency"`
	RecipientName        string      `json:"recipient_name"`
	RecipientPhone       string      `json:"recipient_phone"`
	AddressLine          string      `json:"address_line"`
	City                 string      `json:"city"`
	Latitude             *float64    `json:"latitude,omitempty"`
	Longitude            *float64    `json:"longitude,omitempty"`
	Notes                string      `json:"notes"`
	Items                []OrderItem `json:"items"`
	PaymentTransactionID string      `json:"payment_transaction_id"`
	CancelReason         string      `json:"cancel_reason"`
	PaidAt               *time.Time  `json:"paid_at,omitempty"`
	ExpiresAt            time.Time   `json:"expires_at"`
	CreatedAt            time.Time   `json:"created_at"`
	UpdatedAt            time.Time   `json:"updated_at"`
	StockReserved        bool        `json:"stock_reserved"`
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

type PaymentSource interface {
	Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (string, error)
}

type Page struct {
	Limit  int
	Offset int
}

func normalizePage(limit, offset int) (Page, error) {
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 || offset < 0 {
		return Page{}, ErrInvalidInput
	}
	return Page{Limit: limit, Offset: offset}, nil
}

func validateStore(input StoreInput) error {
	if strings.TrimSpace(input.Name) == "" || len(input.Name) > 160 {
		return ErrInvalidInput
	}
	if input.HasLocation &&
		(input.Latitude < -90 || input.Latitude > 90 || input.Longitude < -180 || input.Longitude > 180) {
		return ErrInvalidInput
	}
	if input.HasLocation &&
		(math.IsNaN(input.Latitude) || math.IsInf(input.Latitude, 0) ||
			math.IsNaN(input.Longitude) || math.IsInf(input.Longitude, 0)) {
		return ErrInvalidInput
	}
	return nil
}

func validateProduct(input ProductInput) error {
	if strings.TrimSpace(input.BusinessID) == "" ||
		strings.TrimSpace(input.Name) == "" ||
		len(input.Name) > 160 ||
		input.Price <= 0 ||
		math.IsNaN(input.Price) ||
		math.IsInf(input.Price, 0) ||
		input.StockQuantity < 0 {
		return ErrInvalidInput
	}
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	if input.Currency != "" && !validCurrency(input.Currency) {
		return ErrInvalidInput
	}
	return nil
}

func validCurrency(currency string) bool {
	if len(currency) != 3 {
		return false
	}
	for _, char := range currency {
		if char < 'A' || char > 'Z' {
			return false
		}
	}
	return true
}
