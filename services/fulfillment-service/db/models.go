package db

import (
	"database/sql"
	"time"
)

type Order struct {
	ID               string         `json:"id"`
	UserID           string         `json:"user_id"`
	ParentOrderID    sql.NullString `json:"parent_order_id"`
	DriverID         sql.NullString `json:"driver_id"`
	TotalAmount      string         `json:"total_amount"`
	DeliveryFee      string         `json:"delivery_fee"`
	Currency         string         `json:"currency"`
	Status           string         `json:"status"`
	ShippingAddressID sql.NullString `json:"shipping_address_id"`
	CreatedAt        sql.NullTime   `json:"created_at"`
	UpdatedAt        sql.NullTime   `json:"updated_at"`
}

type OrderItem struct {
	ID        string    `json:"id"`
	OrderID   string    `json:"order_id"`
	BusinessID string   `json:"business_id"`
	ItemID    string    `json:"item_id"`
	ItemType  string    `json:"item_type"`
	Quantity  int32     `json:"quantity"`
	UnitPrice string    `json:"unit_price"`
	CreatedAt time.Time `json:"created_at"`
}

type FulfillmentTask struct {
	ID               string         `json:"id"`
	OrderID          string         `json:"order_id"`
	DriverID         sql.NullString `json:"driver_id"`
	Status           string         `json:"status"`
	PickupAddressID  sql.NullString `json:"pickup_address_id"`
	DropoffAddressID sql.NullString `json:"dropoff_address_id"`
	AssignedAt       sql.NullTime   `json:"assigned_at"`
	PickedUpAt       sql.NullTime   `json:"picked_up_at"`
	DeliveredAt      sql.NullTime   `json:"delivered_at"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
}
