package services

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
)

var (
	ErrInvalidInput          = errors.New("invalid food catalogue request")
	ErrNotFound              = errors.New("food catalogue record not found")
	ErrRestaurantUnavailable = errors.New("restaurant is unavailable")
	ErrOutOfStock            = errors.New("one or more menu items are out of stock")
	ErrOrderNotCancellable   = errors.New("order can only be cancelled while pending payment")
	ErrOrderNotPayable       = errors.New("order is not payable")
	ErrOrderExpired          = errors.New("the order payment window has expired")
	ErrPaymentUnavailable    = errors.New("wallet payment is unavailable")
	ErrInsufficientFunds     = errors.New("insufficient wallet funds")
	ErrPaymentRejected       = errors.New("wallet payment was rejected")
)

const (
	OrderStatusPendingPayment = "pending_payment"
	OrderStatusPaid           = "paid"
	OrderStatusCancelled      = "cancelled"
	OrderStatusExpired        = "expired"

	PaymentStatusUnpaid = "unpaid"
	PaymentStatusPaid   = "paid"
)

type Restaurant struct {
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

type MenuItem struct {
	ID             string    `json:"id"`
	BusinessID     string    `json:"business_id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Price          float64   `json:"price"`
	Currency       string    `json:"currency"`
	Category       string    `json:"category"`
	ImageURLs      []string  `json:"image_urls"`
	IsAvailable    bool      `json:"is_available"`
	StockQuantity  int       `json:"stock_quantity"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	RestaurantName string    `json:"restaurant_name"`
}

type RestaurantInput struct {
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

type MenuItemInput struct {
	BusinessID    string
	Name          string
	Description   string
	Price         float64
	Currency      string
	Category      string
	ImageURLs     []string
	IsAvailable   bool
	StockQuantity int
}

type OrderItem struct {
	MenuItemID string
	Name       string
	UnitPrice  float64
	Quantity   int
	LineTotal  float64
}

type Order struct {
	ID                   string
	UserID               string
	RestaurantID         string
	MerchantID           string
	RestaurantName       string
	PickupLatitude       float64
	PickupLongitude      float64
	Status               string
	PaymentStatus        string
	Subtotal             float64
	DeliveryFee          float64
	Total                float64
	Currency             string
	DeliveryAddress      string
	DeliveryCity         string
	DeliveryLatitude     float64
	DeliveryLongitude    float64
	Notes                string
	Items                []OrderItem
	PaymentTransactionID string
	DispatchStatus       string
	DispatchDeliveryID   string
	DispatchError        string
	CancelReason         string
	PaidAt               *time.Time
	ExpiresAt            time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type OrderLineInput struct {
	MenuItemID string
	Quantity   int
}

type CreateOrderInput struct {
	RestaurantID      string
	Items             []OrderLineInput
	DeliveryAddress   string
	DeliveryCity      string
	DeliveryLatitude  float64
	DeliveryLongitude float64
	Notes             string
}

type PaymentSource interface {
	Debit(ctx context.Context, userID string, amount float64, currency, source, reference, idempotencyKey string) (string, error)
}

type DeliverySource interface {
	RequestDelivery(ctx context.Context, order Order) (string, error)
	ListOrderDeliveries(ctx context.Context, orderID string) (string, error)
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

func validateRestaurant(input RestaurantInput) error {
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

func validateMenuItem(input MenuItemInput) error {
	if strings.TrimSpace(input.BusinessID) == "" ||
		strings.TrimSpace(input.Name) == "" ||
		len(input.Name) > 160 ||
		input.Price <= 0 ||
		math.IsNaN(input.Price) ||
		math.IsInf(input.Price, 0) {
		return ErrInvalidInput
	}
	if input.StockQuantity < 0 {
		return ErrInvalidInput
	}
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	if input.Currency != "" && !validCurrency(input.Currency) {
		return ErrInvalidInput
	}
	for _, imageURL := range input.ImageURLs {
		if strings.TrimSpace(imageURL) == "" {
			return ErrInvalidInput
		}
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
