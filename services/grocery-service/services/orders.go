package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (s *Service) CreateOrder(ctx context.Context, userID string, input CreateOrderInput) (Order, error) {
	userID = strings.TrimSpace(userID)
	storeID := strings.TrimSpace(input.StoreID)
	input.RecipientName = strings.TrimSpace(input.RecipientName)
	input.RecipientPhone = strings.TrimSpace(input.RecipientPhone)
	input.AddressLine = strings.TrimSpace(input.AddressLine)
	input.City = strings.TrimSpace(input.City)
	if userID == "" || storeID == "" || len(input.Items) == 0 ||
		input.RecipientName == "" || input.RecipientPhone == "" ||
		input.AddressLine == "" || input.City == "" {
		return Order{}, fmt.Errorf("%w: user, store, items and delivery details are required", ErrInvalidInput)
	}
	if _, err := uuid.Parse(storeID); err != nil {
		return Order{}, fmt.Errorf("%w: store id is invalid", ErrInvalidInput)
	}
	if (input.Latitude == nil) != (input.Longitude == nil) {
		return Order{}, fmt.Errorf("%w: both delivery coordinates must be provided together", ErrInvalidInput)
	}
	if input.Latitude != nil &&
		(*input.Latitude < -90 || *input.Latitude > 90 || *input.Longitude < -180 || *input.Longitude > 180 ||
			math.IsNaN(*input.Latitude) || math.IsInf(*input.Latitude, 0) ||
			math.IsNaN(*input.Longitude) || math.IsInf(*input.Longitude, 0)) {
		return Order{}, fmt.Errorf("%w: delivery coordinates are invalid", ErrInvalidInput)
	}

	quantities := make(map[string]int, len(input.Items))
	for _, line := range input.Items {
		productID := strings.TrimSpace(line.ProductID)
		if productID == "" || line.Quantity < 1 || line.Quantity > 99 {
			return Order{}, fmt.Errorf("%w: each item needs a product and quantity from 1 to 99", ErrInvalidInput)
		}
		if _, err := uuid.Parse(productID); err != nil {
			return Order{}, fmt.Errorf("%w: product id is invalid", ErrInvalidInput)
		}
		quantities[productID] += line.Quantity
		if quantities[productID] > 99 {
			return Order{}, fmt.Errorf("%w: item quantity exceeds 99", ErrInvalidInput)
		}
	}
	productIDs := make([]string, 0, len(quantities))
	for productID := range quantities {
		productIDs = append(productIDs, productID)
	}
	sort.Strings(productIDs)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin grocery order: %w", err)
	}
	defer tx.Rollback()

	var storeName string
	if err := tx.QueryRowContext(ctx, `
		SELECT name FROM grocery.stores WHERE id = $1 AND status = 'active'`,
		storeID).Scan(&storeName); errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrStoreUnavailable
	} else if err != nil {
		return Order{}, fmt.Errorf("load grocery store: %w", err)
	}

	items := make([]OrderItem, 0, len(productIDs))
	subtotal := 0.0
	for _, productID := range productIDs {
		var product Product
		err := tx.QueryRowContext(ctx, `
			SELECT id, name, price_kes, currency, stock_quantity, is_available
			FROM grocery.products
			WHERE id = $1 AND store_id = $2
			FOR UPDATE`, productID, storeID).Scan(
			&product.ID, &product.Name, &product.Price, &product.Currency,
			&product.StockQuantity, &product.IsAvailable,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return Order{}, fmt.Errorf("%w: product is not in this store", ErrOutOfStock)
		}
		if err != nil {
			return Order{}, fmt.Errorf("lock grocery product: %w", err)
		}
		quantity := quantities[productID]
		if !product.IsAvailable || product.StockQuantity < quantity {
			return Order{}, fmt.Errorf("%w: %s", ErrOutOfStock, product.Name)
		}
		if strings.ToUpper(product.Currency) != "KES" {
			return Order{}, fmt.Errorf("%w: only KES products can be checked out", ErrInvalidInput)
		}
		lineTotal := roundMoney(product.Price * float64(quantity))
		subtotal += lineTotal
		items = append(items, OrderItem{
			ProductID: product.ID,
			Name:      product.Name,
			UnitPrice: product.Price,
			Quantity:  quantity,
			LineTotal: lineTotal,
		})
	}
	subtotal = roundMoney(subtotal)
	now := s.now().UTC()
	expiresAt := now.Add(s.hold)
	var orderID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO grocery.orders
			(user_id, store_id, status, payment_status, subtotal_kes,
			 delivery_fee_kes, total_kes, currency, recipient_name,
			 recipient_phone, address_line, city, latitude, longitude, notes,
			 stock_reserved, expires_at, created_at, updated_at)
		VALUES ($1, $2, 'pending_payment', 'unpaid', $3, 0, $3, 'KES',
		        $4, $5, $6, $7, $8, $9, $10, TRUE, $11, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		RETURNING id`,
		userID, storeID, subtotal, input.RecipientName, input.RecipientPhone,
		input.AddressLine, input.City, input.Latitude, input.Longitude,
		strings.TrimSpace(input.Notes), expiresAt).Scan(&orderID)
	if err != nil {
		return Order{}, fmt.Errorf("create grocery order: %w", err)
	}

	for _, item := range items {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO grocery.order_items
				(order_id, product_id, name_snapshot, unit_price_kes, quantity, line_total_kes)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			orderID, item.ProductID, item.Name, item.UnitPrice, item.Quantity, item.LineTotal); err != nil {
			return Order{}, fmt.Errorf("create grocery order item: %w", err)
		}
		result, err := tx.ExecContext(ctx, `
			UPDATE grocery.products
			SET stock_quantity = stock_quantity - $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND stock_quantity >= $2 AND is_available`,
			item.ProductID, item.Quantity)
		if err != nil {
			return Order{}, fmt.Errorf("reserve grocery stock: %w", err)
		}
		affected, _ := result.RowsAffected()
		if affected != 1 {
			return Order{}, ErrOutOfStock
		}
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit grocery order: %w", err)
	}
	return s.GetOrder(ctx, userID, orderID)
}

func (s *Service) ListMyOrders(ctx context.Context, userID string, limit, offset int) ([]Order, error) {
	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, groceryOrderSelect+`
		WHERE o.user_id = $1
		ORDER BY o.created_at DESC
		LIMIT $2 OFFSET $3`, strings.TrimSpace(userID), page.Limit, page.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders := make([]Order, 0)
	for rows.Next() {
		order, err := scanGroceryOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range orders {
		orders[i].Items, err = s.loadOrderItems(ctx, orders[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return orders, nil
}

func (s *Service) GetOrder(ctx context.Context, userID, id string) (Order, error) {
	if _, err := uuid.Parse(strings.TrimSpace(id)); err != nil {
		return Order{}, fmt.Errorf("%w: order id is invalid", ErrInvalidInput)
	}
	order, err := scanGroceryOrder(s.db.QueryRowContext(ctx, groceryOrderSelect+`
		WHERE o.id = $1 AND o.user_id = $2`, strings.TrimSpace(id), strings.TrimSpace(userID)))
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	order.Items, err = s.loadOrderItems(ctx, order.ID)
	if err != nil {
		return Order{}, err
	}
	return order, nil
}

func (s *Service) PayOrder(ctx context.Context, userID, id string) (Order, error) {
	userID, id = strings.TrimSpace(userID), strings.TrimSpace(id)
	if userID == "" || id == "" {
		return Order{}, fmt.Errorf("%w: user and order are required", ErrInvalidInput)
	}
	if _, err := uuid.Parse(id); err != nil {
		return Order{}, fmt.Errorf("%w: order id is invalid", ErrInvalidInput)
	}
	if s.wallet == nil {
		return Order{}, ErrPaymentUnavailable
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin grocery payment: %w", err)
	}
	defer tx.Rollback()

	var orderStatus, paymentStatus, currency string
	var total float64
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT status, payment_status, total_kes, currency, expires_at
		FROM grocery.orders WHERE id = $1 AND user_id = $2 FOR UPDATE`,
		id, userID).Scan(&orderStatus, &paymentStatus, &total, &currency, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("load grocery order: %w", err)
	}
	if paymentStatus == PaymentStatusPaid {
		if err := tx.Rollback(); err != nil {
			return Order{}, fmt.Errorf("release grocery order lock: %w", err)
		}
		return s.GetOrder(ctx, userID, id)
	}
	if orderStatus == OrderStatusExpired {
		return Order{}, ErrOrderExpired
	}
	if orderStatus != OrderStatusPendingPayment {
		return Order{}, ErrOrderNotPayable
	}
	if !expiresAt.After(s.now().UTC()) {
		if err := releaseOrderStock(ctx, tx, id); err != nil {
			return Order{}, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE grocery.orders
			SET status = 'expired', stock_reserved = FALSE,
			    cancel_reason = 'payment window expired', updated_at = CURRENT_TIMESTAMP
			WHERE id = $1`, id); err != nil {
			return Order{}, fmt.Errorf("expire grocery order: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return Order{}, fmt.Errorf("commit grocery expiry: %w", err)
		}
		return Order{}, ErrOrderExpired
	}
	if total <= 0 {
		return Order{}, ErrOrderNotPayable
	}
	transactionID, err := s.wallet.Debit(ctx, userID, total, currency, "grocery", id, "grocery-order:"+id)
	if err != nil {
		if errors.Is(err, ErrInsufficientFunds) || errors.Is(err, ErrPaymentUnavailable) || errors.Is(err, ErrPaymentRejected) {
			return Order{}, err
		}
		return Order{}, fmt.Errorf("%w: %v", ErrPaymentRejected, err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE grocery.orders
		SET status = 'paid', payment_status = 'paid', stock_reserved = FALSE,
		    payment_transaction_id = $3, paid_at = CURRENT_TIMESTAMP,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_id = $2
		  AND status = 'pending_payment' AND payment_status = 'unpaid'`,
		id, userID, transactionID)
	if err != nil {
		return Order{}, fmt.Errorf("mark grocery order paid: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return Order{}, ErrOrderNotPayable
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit grocery payment: %w", err)
	}
	return s.GetOrder(ctx, userID, id)
}

func (s *Service) CancelOrder(ctx context.Context, userID, id, reason string) (Order, error) {
	userID, id, reason = strings.TrimSpace(userID), strings.TrimSpace(id), strings.TrimSpace(reason)
	if len(reason) > 250 {
		return Order{}, fmt.Errorf("%w: cancellation reason is too long", ErrInvalidInput)
	}
	if userID == "" || id == "" {
		return Order{}, fmt.Errorf("%w: user and order are required", ErrInvalidInput)
	}
	if _, err := uuid.Parse(id); err != nil {
		return Order{}, fmt.Errorf("%w: order id is invalid", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin grocery cancellation: %w", err)
	}
	defer tx.Rollback()
	var orderStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT status FROM grocery.orders
		WHERE id = $1 AND user_id = $2 FOR UPDATE`, id, userID).Scan(&orderStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("load grocery order: %w", err)
	}
	if orderStatus != OrderStatusPendingPayment {
		return Order{}, ErrOrderNotCancellable
	}
	if err := releaseOrderStock(ctx, tx, id); err != nil {
		return Order{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE grocery.orders
		SET status = 'cancelled', stock_reserved = FALSE,
		    cancel_reason = $2, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, id, reason); err != nil {
		return Order{}, fmt.Errorf("cancel grocery order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit grocery cancellation: %w", err)
	}
	return s.GetOrder(ctx, userID, id)
}

func (s *Service) ExpirePending(ctx context.Context) (int, error) {
	expired := 0
	for {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return expired, err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT id FROM grocery.orders
			WHERE status = 'pending_payment' AND expires_at <= CURRENT_TIMESTAMP
			ORDER BY expires_at ASC
			LIMIT 50
			FOR UPDATE SKIP LOCKED`)
		if err != nil {
			tx.Rollback()
			return expired, err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				tx.Rollback()
				return expired, err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			tx.Rollback()
			return expired, err
		}
		rows.Close()
		if len(ids) == 0 {
			tx.Rollback()
			return expired, nil
		}
		for _, id := range ids {
			if err := releaseOrderStock(ctx, tx, id); err != nil {
				tx.Rollback()
				return expired, err
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE grocery.orders
				SET status = 'expired', stock_reserved = FALSE,
				    cancel_reason = 'payment window expired', updated_at = CURRENT_TIMESTAMP
				WHERE id = $1`, id); err != nil {
				tx.Rollback()
				return expired, err
			}
			expired++
		}
		if err := tx.Commit(); err != nil {
			return expired, err
		}
	}
}

func (s *Service) loadOrderItems(ctx context.Context, orderID string) ([]OrderItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT product_id, name_snapshot, unit_price_kes, quantity, line_total_kes
		FROM grocery.order_items WHERE order_id = $1 ORDER BY name_snapshot`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]OrderItem, 0)
	for rows.Next() {
		var item OrderItem
		if err := rows.Scan(&item.ProductID, &item.Name, &item.UnitPrice, &item.Quantity, &item.LineTotal); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const groceryOrderSelect = `
	SELECT o.id, o.user_id, o.store_id, st.name, o.status, o.payment_status,
	       o.subtotal_kes, o.delivery_fee_kes, o.total_kes, o.currency,
	       o.recipient_name, o.recipient_phone, o.address_line, o.city,
	       o.latitude, o.longitude, o.notes, o.payment_transaction_id,
	       o.cancel_reason, o.paid_at, o.expires_at, o.created_at, o.updated_at,
	       o.stock_reserved
	FROM grocery.orders o
	JOIN grocery.stores st ON st.id = o.store_id`

func releaseOrderStock(ctx context.Context, tx *sql.Tx, orderID string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT product_id, quantity FROM grocery.order_items WHERE order_id = $1`, orderID)
	if err != nil {
		return fmt.Errorf("load grocery order stock: %w", err)
	}
	type line struct {
		productID string
		quantity  int
	}
	var lines []line
	for rows.Next() {
		var item line
		if err := rows.Scan(&item.productID, &item.quantity); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range lines {
		if _, err := tx.ExecContext(ctx, `
			UPDATE grocery.products
			SET stock_quantity = stock_quantity + $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1`, item.productID, item.quantity); err != nil {
			return fmt.Errorf("release grocery stock: %w", err)
		}
	}
	return nil
}

type orderScanner interface {
	Scan(dest ...any) error
}

func scanGroceryOrder(row orderScanner) (Order, error) {
	var order Order
	var latitude, longitude sql.NullFloat64
	var paidAt sql.NullTime
	err := row.Scan(
		&order.ID, &order.UserID, &order.StoreID, &order.StoreName,
		&order.Status, &order.PaymentStatus, &order.Subtotal, &order.DeliveryFee,
		&order.Total, &order.Currency, &order.RecipientName, &order.RecipientPhone,
		&order.AddressLine, &order.City, &latitude, &longitude, &order.Notes,
		&order.PaymentTransactionID, &order.CancelReason, &paidAt, &order.ExpiresAt,
		&order.CreatedAt, &order.UpdatedAt, &order.StockReserved,
	)
	if err != nil {
		return Order{}, err
	}
	if latitude.Valid {
		order.Latitude = &latitude.Float64
	}
	if longitude.Valid {
		order.Longitude = &longitude.Float64
	}
	if paidAt.Valid {
		order.PaidAt = &paidAt.Time
	}
	return order, nil
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}
