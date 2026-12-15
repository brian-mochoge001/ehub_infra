package db

import (
	"context"
	"database/sql"
)

type DBTX interface {
	ExecContext(context.Context, string, ...interface{}) (sql.Result, error)
	PrepareContext(context.Context, string) (*sql.Stmt, error)
	QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...interface{}) *sql.Row
}

type Store struct {
	db DBTX
}

func NewStore(db DBTX) *Store {
	return &Store{db: db}
}

func (s *Store) Ping(ctx context.Context) error {
	if pinger, ok := s.db.(interface{ PingContext(context.Context) error }); ok {
		return pinger.PingContext(ctx)
	}
	return nil
}

func (s *Store) GetOrderByID(ctx context.Context, orderID string) (Order, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, user_id, parent_order_id, driver_id, total_amount, delivery_fee, currency, status, shipping_address_id, created_at, updated_at FROM orders WHERE id = $1`, orderID)
	var o Order
	if err := row.Scan(&o.ID, &o.UserID, &o.ParentOrderID, &o.DriverID, &o.TotalAmount, &o.DeliveryFee, &o.Currency, &o.Status, &o.ShippingAddressID, &o.CreatedAt, &o.UpdatedAt); err != nil {
		return Order{}, err
	}
	return o, nil
}

func (s *Store) UpdateOrderStatus(ctx context.Context, orderID, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE orders SET status = $1, updated_at = CURRENT_TIMESTAMP WHERE id = $2`, status, orderID)
	return err
}

func (s *Store) AssignDriver(ctx context.Context, orderID, driverID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE orders SET driver_id = $1, status = 'assigned', updated_at = CURRENT_TIMESTAMP WHERE id = $2`, driverID, orderID)
	return err
}

func (s *Store) GetOrderStatus(ctx context.Context, orderID string) (string, error) {
	row := s.db.QueryRowContext(ctx, `SELECT status FROM orders WHERE id = $1`, orderID)
	var status string
	if err := row.Scan(&status); err != nil {
		return "", err
	}
	return status, nil
}
