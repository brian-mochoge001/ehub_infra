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
)

const orderSelect = `
	SELECT o.id, o.user_id, o.restaurant_id, o.merchant_id, r.name,
	       o.pickup_latitude, o.pickup_longitude, o.status, o.payment_status,
	       o.subtotal_kes, o.delivery_fee_kes, o.total_kes, o.currency,
	       o.delivery_address, o.delivery_city, o.delivery_latitude, o.delivery_longitude,
	       o.notes, o.payment_transaction_id, o.dispatch_status, o.dispatch_delivery_id,
	       o.dispatch_error, o.cancel_reason, o.paid_at, o.expires_at, o.created_at, o.updated_at
	FROM food.orders o
	JOIN food.restaurants r ON r.id = o.restaurant_id`

func (s *Service) CreateOrder(ctx context.Context, userID string, input CreateOrderInput) (Order, error) {
	userID = strings.TrimSpace(userID)
	input.RestaurantID = strings.TrimSpace(input.RestaurantID)
	input.DeliveryAddress = strings.TrimSpace(input.DeliveryAddress)
	if userID == "" || input.RestaurantID == "" || len(input.Items) == 0 || input.DeliveryAddress == "" {
		return Order{}, fmt.Errorf("%w: user, restaurant, items and delivery address are required", ErrInvalidInput)
	}
	if math.IsNaN(input.DeliveryLatitude) || math.IsInf(input.DeliveryLatitude, 0) ||
		math.IsNaN(input.DeliveryLongitude) || math.IsInf(input.DeliveryLongitude, 0) ||
		input.DeliveryLatitude < -90 || input.DeliveryLatitude > 90 ||
		input.DeliveryLongitude < -180 || input.DeliveryLongitude > 180 {
		return Order{}, fmt.Errorf("%w: delivery coordinates are invalid", ErrInvalidInput)
	}

	quantities := make(map[string]int, len(input.Items))
	for _, line := range input.Items {
		id := strings.TrimSpace(line.MenuItemID)
		if id == "" || line.Quantity < 1 || line.Quantity > 99 {
			return Order{}, fmt.Errorf("%w: each item needs a menu item and quantity 1-99", ErrInvalidInput)
		}
		quantities[id] += line.Quantity
		if quantities[id] > 99 {
			return Order{}, fmt.Errorf("%w: item quantity is too large", ErrInvalidInput)
		}
	}
	itemIDs := make([]string, 0, len(quantities))
	for id := range quantities {
		itemIDs = append(itemIDs, id)
	}
	sort.Strings(itemIDs)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin food order: %w", err)
	}
	defer tx.Rollback()

	var restaurantName, merchantID string
	var pickupLatitude, pickupLongitude sql.NullFloat64
	err = tx.QueryRowContext(ctx, `
		SELECT name, merchant_id, latitude, longitude FROM food.restaurants
		WHERE id = $1 AND status = 'active'`, input.RestaurantID).Scan(
		&restaurantName, &merchantID, &pickupLatitude, &pickupLongitude)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrRestaurantUnavailable
	}
	if err != nil {
		return Order{}, fmt.Errorf("load food restaurant: %w", err)
	}
	if !pickupLatitude.Valid || !pickupLongitude.Valid {
		return Order{}, fmt.Errorf("%w: restaurant delivery location is not configured", ErrRestaurantUnavailable)
	}

	items := make([]OrderItem, 0, len(itemIDs))
	var subtotal float64
	currency := ""
	for _, id := range itemIDs {
		var item OrderItem
		var available bool
		var stock int
		var itemCurrency string
		err = tx.QueryRowContext(ctx, `
			SELECT id, name, price_kes, currency, is_available, stock_quantity
			FROM food.menu_items
			WHERE id = $1 AND restaurant_id = $2
			FOR UPDATE`, id, input.RestaurantID).Scan(
			&item.MenuItemID, &item.Name, &item.UnitPrice, &itemCurrency, &available, &stock,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return Order{}, fmt.Errorf("%w: a menu item is not in this restaurant", ErrOutOfStock)
		}
		if err != nil {
			return Order{}, fmt.Errorf("lock food menu item: %w", err)
		}
		if !available || stock < quantities[id] {
			return Order{}, fmt.Errorf("%w: %s", ErrOutOfStock, item.Name)
		}
		itemCurrency = strings.ToUpper(strings.TrimSpace(itemCurrency))
		if itemCurrency == "" {
			itemCurrency = "KES"
		}
		if currency == "" {
			currency = itemCurrency
		} else if currency != itemCurrency {
			return Order{}, fmt.Errorf("%w: all menu items must use one currency", ErrInvalidInput)
		}
		item.Quantity = quantities[id]
		item.LineTotal = roundMoney(item.UnitPrice * float64(item.Quantity))
		subtotal += item.LineTotal
		items = append(items, item)
	}
	subtotal = roundMoney(subtotal)
	if subtotal <= 0 {
		return Order{}, fmt.Errorf("%w: order total must be positive", ErrInvalidInput)
	}
	now := s.now().UTC()
	expiresAt := now.Add(s.hold)
	var orderID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO food.orders (
			user_id, restaurant_id, merchant_id, pickup_latitude, pickup_longitude,
			status, payment_status, subtotal_kes,
			delivery_fee_kes, total_kes, currency, delivery_address, delivery_city,
			delivery_latitude, delivery_longitude, notes, expires_at, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, 'pending_payment', 'unpaid', $6, 0, $6, $7, $8, $9, $10, $11, $12, $13,
		        CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		RETURNING id`,
		userID, input.RestaurantID, merchantID, pickupLatitude.Float64, pickupLongitude.Float64,
		subtotal, currency, input.DeliveryAddress, strings.TrimSpace(input.DeliveryCity),
		input.DeliveryLatitude, input.DeliveryLongitude, strings.TrimSpace(input.Notes), expiresAt,
	).Scan(&orderID)
	if err != nil {
		return Order{}, fmt.Errorf("create food order: %w", err)
	}
	for _, item := range items {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO food.order_items
				(order_id, menu_item_id, name_snapshot, unit_price_kes, quantity, line_total_kes)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			orderID, item.MenuItemID, item.Name, item.UnitPrice, item.Quantity, item.LineTotal); err != nil {
			return Order{}, fmt.Errorf("create food order item: %w", err)
		}
		result, err := tx.ExecContext(ctx, `
			UPDATE food.menu_items
			SET stock_quantity = stock_quantity - $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND stock_quantity >= $2 AND is_available`,
			item.MenuItemID, item.Quantity)
		if err != nil {
			return Order{}, fmt.Errorf("reserve food menu stock: %w", err)
		}
		if affected, _ := result.RowsAffected(); affected != 1 {
			return Order{}, ErrOutOfStock
		}
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit food order: %w", err)
	}
	return s.GetOrder(ctx, userID, orderID)
}

func (s *Service) ListMyOrders(ctx context.Context, userID string, limit, offset int) ([]Order, error) {
	if strings.TrimSpace(userID) == "" || limit < 0 || offset < 0 {
		return nil, ErrInvalidInput
	}
	if limit == 0 {
		limit = 20
	}
	if limit > 100 {
		return nil, ErrInvalidInput
	}
	rows, err := s.db.QueryContext(ctx, orderSelect+`
		WHERE o.user_id = $1
		ORDER BY o.created_at DESC
		LIMIT $2 OFFSET $3`, strings.TrimSpace(userID), limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list food orders: %w", err)
	}
	defer rows.Close()
	out := make([]Order, 0)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		order.Items, err = s.loadOrderItems(ctx, order.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, order)
	}
	return out, rows.Err()
}

func (s *Service) GetOrder(ctx context.Context, userID, id string) (Order, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(id) == "" {
		return Order{}, ErrInvalidInput
	}
	order, err := scanOrder(s.db.QueryRowContext(ctx, orderSelect+`
		WHERE o.id = $1 AND o.user_id = $2`, strings.TrimSpace(id), strings.TrimSpace(userID)))
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("load food order: %w", err)
	}
	order.Items, err = s.loadOrderItems(ctx, order.ID)
	if err != nil {
		return Order{}, err
	}
	return order, nil
}

func (s *Service) CancelOrder(ctx context.Context, userID, id, reason string) (Order, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin food order cancellation: %w", err)
	}
	defer tx.Rollback()
	var orderStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT status FROM food.orders
		WHERE id = $1 AND user_id = $2
		FOR UPDATE`, strings.TrimSpace(id), strings.TrimSpace(userID)).Scan(&orderStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("lock food order: %w", err)
	}
	if orderStatus != OrderStatusPendingPayment {
		return Order{}, ErrOrderNotCancellable
	}
	if err := restoreMenuStock(ctx, tx, id); err != nil {
		return Order{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE food.orders SET status = 'cancelled', cancel_reason = $2, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, id, strings.TrimSpace(reason)); err != nil {
		return Order{}, fmt.Errorf("cancel food order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit food cancellation: %w", err)
	}
	return s.GetOrder(ctx, userID, id)
}

func (s *Service) PayOrder(ctx context.Context, userID, id string) (Order, error) {
	userID, id = strings.TrimSpace(userID), strings.TrimSpace(id)
	if userID == "" || id == "" {
		return Order{}, ErrInvalidInput
	}
	if s.wallet == nil {
		return Order{}, ErrPaymentUnavailable
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin food payment: %w", err)
	}
	defer tx.Rollback()
	var orderStatus, paymentStatus, currency string
	var total float64
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT status, payment_status, total_kes, currency, expires_at
		FROM food.orders WHERE id = $1 AND user_id = $2 FOR UPDATE`,
		id, userID).Scan(&orderStatus, &paymentStatus, &total, &currency, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("load food order for payment: %w", err)
	}
	if paymentStatus != PaymentStatusPaid {
		if orderStatus == OrderStatusExpired {
			return Order{}, ErrOrderExpired
		}
		if orderStatus != OrderStatusPendingPayment {
			return Order{}, ErrOrderNotPayable
		}
		if !expiresAt.After(s.now().UTC()) {
			if err := restoreMenuStock(ctx, tx, id); err != nil {
				return Order{}, err
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE food.orders SET status = 'expired', updated_at = CURRENT_TIMESTAMP WHERE id = $1`, id); err != nil {
				return Order{}, fmt.Errorf("expire food order: %w", err)
			}
			if err := tx.Commit(); err != nil {
				return Order{}, fmt.Errorf("commit food order expiry: %w", err)
			}
			return Order{}, ErrOrderExpired
		}
		if total <= 0 {
			return Order{}, ErrOrderNotPayable
		}
		transactionID, err := s.wallet.Debit(ctx, userID, total, currency, "food", id, "food-order:"+id)
		if err != nil {
			if errors.Is(err, ErrInsufficientFunds) || errors.Is(err, ErrPaymentUnavailable) || errors.Is(err, ErrPaymentRejected) {
				return Order{}, err
			}
			return Order{}, fmt.Errorf("%w: %v", ErrPaymentRejected, err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE food.orders SET status = 'paid', payment_status = 'paid',
				payment_transaction_id = $2, paid_at = CURRENT_TIMESTAMP,
				dispatch_status = 'pending', updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND status = 'pending_payment' AND payment_status = 'unpaid'`,
			id, transactionID); err != nil {
			return Order{}, fmt.Errorf("mark food order paid: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit food payment: %w", err)
	}
	if err := s.requestDelivery(ctx, userID, id); err != nil {
		return Order{}, err
	}
	return s.GetOrder(ctx, userID, id)
}

func (s *Service) requestDelivery(ctx context.Context, userID, orderID string) error {
	if s.dispatch == nil {
		return s.markDispatch(ctx, orderID, "failed", "", "Dispatch service is unavailable.")
	}
	order, err := s.GetOrder(ctx, userID, orderID)
	if err != nil {
		return err
	}
	if order.Status != OrderStatusPaid || order.PaymentStatus != PaymentStatusPaid {
		return ErrOrderNotPayable
	}
	if order.DispatchStatus == "requested" {
		return nil
	}
	deliveryID, requestErr := s.dispatch.RequestDelivery(ctx, order)
	if requestErr != nil || deliveryID == "" {
		existingID, listErr := s.dispatch.ListOrderDeliveries(ctx, orderID)
		if listErr == nil && existingID != "" {
			deliveryID = existingID
		} else {
			return s.markDispatch(ctx, orderID, "failed", "", "Courier handoff could not be completed. Retry to try again.")
		}
	}
	return s.markDispatch(ctx, orderID, "requested", deliveryID, "")
}

func (s *Service) markDispatch(ctx context.Context, orderID, status, deliveryID, message string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE food.orders SET dispatch_status = $2, dispatch_delivery_id = $3,
			dispatch_error = $4, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND status = 'paid' AND payment_status = 'paid'`,
		orderID, status, deliveryID, message)
	if err != nil {
		return fmt.Errorf("save food dispatch status: %w", err)
	}
	return nil
}

func (s *Service) ExpirePending(ctx context.Context) (int, error) {
	expired := 0
	for {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return expired, err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT id FROM food.orders
			WHERE status = 'pending_payment' AND expires_at <= CURRENT_TIMESTAMP
			ORDER BY expires_at LIMIT 50 FOR UPDATE SKIP LOCKED`)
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
			if err := restoreMenuStock(ctx, tx, id); err != nil {
				tx.Rollback()
				return expired, err
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE food.orders SET status = 'expired', updated_at = CURRENT_TIMESTAMP WHERE id = $1`, id); err != nil {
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

func restoreMenuStock(ctx context.Context, tx *sql.Tx, orderID string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE food.menu_items mi
		SET stock_quantity = mi.stock_quantity + oi.quantity, updated_at = CURRENT_TIMESTAMP
		FROM food.order_items oi
		WHERE oi.order_id = $1 AND mi.id = oi.menu_item_id`, orderID)
	if err != nil {
		return fmt.Errorf("release food menu stock: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(...any) error
}

func scanOrder(row rowScanner) (Order, error) {
	var order Order
	var paidAt sql.NullTime
	err := row.Scan(
		&order.ID, &order.UserID, &order.RestaurantID, &order.MerchantID, &order.RestaurantName,
		&order.PickupLatitude, &order.PickupLongitude,
		&order.Status, &order.PaymentStatus, &order.Subtotal, &order.DeliveryFee,
		&order.Total, &order.Currency, &order.DeliveryAddress, &order.DeliveryCity,
		&order.DeliveryLatitude, &order.DeliveryLongitude, &order.Notes,
		&order.PaymentTransactionID, &order.DispatchStatus, &order.DispatchDeliveryID,
		&order.DispatchError, &order.CancelReason, &paidAt, &order.ExpiresAt, &order.CreatedAt, &order.UpdatedAt,
	)
	if err != nil {
		return Order{}, err
	}
	if paidAt.Valid {
		order.PaidAt = &paidAt.Time
	}
	return order, nil
}

func (s *Service) loadOrderItems(ctx context.Context, orderID string) ([]OrderItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT menu_item_id, name_snapshot, unit_price_kes, quantity, line_total_kes
		FROM food.order_items WHERE order_id = $1 ORDER BY id`, orderID)
	if err != nil {
		return nil, fmt.Errorf("load food order items: %w", err)
	}
	defer rows.Close()
	items := make([]OrderItem, 0)
	for rows.Next() {
		var item OrderItem
		if err := rows.Scan(&item.MenuItemID, &item.Name, &item.UnitPrice, &item.Quantity, &item.LineTotal); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func roundMoney(amount float64) float64 {
	return math.Round(amount*100) / 100
}
