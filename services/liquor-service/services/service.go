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

type EligibilitySource interface {
	Check(ctx context.Context, userID string) (Eligibility, error)
}

type Service struct {
	db       *sql.DB
	identity EligibilitySource
	wallet   PaymentSource
	dispatch DispatchSource
	hold     time.Duration
	now      func() time.Time
}

func New(db *sql.DB, identity EligibilitySource, wallet PaymentSource, holdMinutes int, dispatchers ...DispatchSource) *Service {
	if holdMinutes <= 0 {
		holdMinutes = 15
	}
	var dispatcher DispatchSource
	if len(dispatchers) > 0 {
		dispatcher = dispatchers[0]
	}
	return &Service{
		db:       db,
		identity: identity,
		wallet:   wallet,
		dispatch: dispatcher,
		hold:     time.Duration(holdMinutes) * time.Minute,
		now:      time.Now,
	}
}

func (s *Service) ListCategories(ctx context.Context) ([]Category, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, slug, name, group_name, sort_order
		FROM liquor.categories
		WHERE is_active = TRUE
		ORDER BY sort_order ASC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var category Category
		if err := rows.Scan(&category.ID, &category.Slug, &category.Name,
			&category.GroupName, &category.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, category)
	}
	return out, rows.Err()
}

func (s *Service) ListStores(ctx context.Context, city, query string, limit, offset int) ([]Store, error) {
	limit, offset = page(limit, offset, 50)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, merchant_id, name, description, address, city, phone,
		       latitude, longitude, image_url, status, created_at, updated_at
		FROM liquor.stores
		WHERE status = 'active'
		  AND ($1 = '' OR city ILIKE '%' || $1 || '%')
		  AND ($2 = '' OR name ILIKE '%' || $2 || '%' OR description ILIKE '%' || $2 || '%')
		ORDER BY name ASC
		LIMIT $3 OFFSET $4`,
		strings.TrimSpace(city), strings.TrimSpace(query), limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Store
	for rows.Next() {
		store, err := scanStore(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, store)
	}
	return out, rows.Err()
}

const productSelect = `
	SELECT p.id, p.store_id, p.category_id, c.slug, p.name, p.brand,
	       p.description, p.volume_ml, p.abv, p.price_kes, p.currency,
	       p.stock_quantity, p.image_url, p.status, p.created_at, p.updated_at
	FROM liquor.products p
	JOIN liquor.categories c ON c.id = p.category_id
	JOIN liquor.stores st ON st.id = p.store_id`

func (s *Service) ListProducts(ctx context.Context, storeID, categorySlug, query string, limit, offset int) ([]Product, error) {
	limit, offset = page(limit, offset, 50)
	rows, err := s.db.QueryContext(ctx, productSelect+`
		WHERE p.status = 'active' AND st.status = 'active'
		  AND ($1 = '' OR p.store_id = $1)
		  AND ($2 = '' OR c.slug = $2)
		  AND ($3 = '' OR p.name ILIKE '%' || $3 || '%' OR p.brand ILIKE '%' || $3 || '%')
		ORDER BY p.name ASC
		LIMIT $4 OFFSET $5`,
		strings.TrimSpace(storeID), strings.TrimSpace(categorySlug),
		strings.TrimSpace(query), limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Product
	for rows.Next() {
		product, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, product)
	}
	return out, rows.Err()
}

func (s *Service) GetProduct(ctx context.Context, id string) (Product, error) {
	product, err := scanProduct(s.db.QueryRowContext(ctx, productSelect+`
		WHERE p.id = $1 AND p.status = 'active' AND st.status = 'active'`, strings.TrimSpace(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return product, err
}

func (s *Service) productByID(ctx context.Context, id string) (Product, error) {
	product, err := scanProduct(s.db.QueryRowContext(ctx, productSelect+`
		WHERE p.id = $1`, strings.TrimSpace(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return product, err
}

func (s *Service) CreateOrder(ctx context.Context, userID string, input CreateOrderInput) (Order, error) {
	userID = strings.TrimSpace(userID)
	storeID := strings.TrimSpace(input.StoreID)
	if userID == "" || storeID == "" || len(input.Items) == 0 {
		return Order{}, fmt.Errorf("%w: user, store and at least one item are required", ErrInvalidInput)
	}
	recipientName := strings.TrimSpace(input.RecipientName)
	recipientPhone := strings.TrimSpace(input.RecipientPhone)
	addressLine := strings.TrimSpace(input.AddressLine)
	city := strings.TrimSpace(input.City)
	if recipientName == "" || recipientPhone == "" || addressLine == "" || city == "" {
		return Order{}, fmt.Errorf("%w: recipient name, phone, address and city are required", ErrInvalidInput)
	}

	eligibility, err := s.identity.Check(ctx, userID)
	if err != nil {
		return Order{}, fmt.Errorf("%w: %v", ErrKYCUnavailable, err)
	}
	if !eligibility.Eligible {
		reason := strings.TrimSpace(eligibility.Reason)
		if reason == "" {
			reason = "no approved national ID verification"
		}
		return Order{}, fmt.Errorf("%w: %s", ErrKYCRequired, reason)
	}
	if eligibility.VerifiedFullName == "" || !RecipientMatches(eligibility.VerifiedFullName, recipientName) {
		return Order{}, fmt.Errorf("%w: the delivery name must match the approved ID", ErrRecipientMismatch)
	}

	quantities := make(map[string]int, len(input.Items))
	for _, line := range input.Items {
		productID := strings.TrimSpace(line.ProductID)
		if productID == "" || line.Quantity <= 0 || line.Quantity > 99 {
			return Order{}, fmt.Errorf("%w: each item needs a product and quantity 1-99", ErrInvalidInput)
		}
		quantities[productID] += line.Quantity
		if quantities[productID] > 99 {
			return Order{}, fmt.Errorf("%w: quantity is too large", ErrInvalidInput)
		}
	}
	productIDs := make([]string, 0, len(quantities))
	for productID := range quantities {
		productIDs = append(productIDs, productID)
	}
	sort.Strings(productIDs)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin liquor order: %w", err)
	}
	defer tx.Rollback()

	var storeName string
	err = tx.QueryRowContext(ctx, `
		SELECT name FROM liquor.stores
		WHERE id = $1 AND status = 'active'`, storeID).Scan(&storeName)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrStoreUnavailable
	}
	if err != nil {
		return Order{}, fmt.Errorf("load liquor store: %w", err)
	}

	items := make([]OrderItem, 0, len(productIDs))
	subtotal := 0.0
	for _, productID := range productIDs {
		var product Product
		var abv sql.NullFloat64
		err = tx.QueryRowContext(ctx, `
			SELECT id, name, brand, price_kes, stock_quantity, status, abv
			FROM liquor.products
			WHERE id = $1 AND store_id = $2
			FOR UPDATE`, productID, storeID).Scan(
			&product.ID, &product.Name, &product.Brand, &product.PriceKes,
			&product.StockQuantity, &product.Status, &abv,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return Order{}, fmt.Errorf("%w: product %s is not in this store", ErrOutOfStock, productID)
		}
		if err != nil {
			return Order{}, fmt.Errorf("lock liquor product: %w", err)
		}
		if product.Status != ProductStatusActive || product.StockQuantity < quantities[productID] {
			return Order{}, fmt.Errorf("%w: %s", ErrOutOfStock, product.Name)
		}
		product.ABV = nullableFloat(abv)
		lineTotal := roundMoney(product.PriceKes * float64(quantities[productID]))
		subtotal += lineTotal
		items = append(items, OrderItem{
			ProductID:    product.ID,
			Name:         product.Name,
			Brand:        product.Brand,
			UnitPriceKes: product.PriceKes,
			Quantity:     quantities[productID],
			LineTotalKes: lineTotal,
		})
	}
	subtotal = roundMoney(subtotal)
	total := subtotal
	now := s.now().UTC()
	expiresAt := now.Add(s.hold)

	var orderID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO liquor.orders
		    (user_id, store_id, status, payment_status, subtotal_kes,
		     delivery_fee_kes, total_kes, currency, recipient_name,
		     recipient_phone, address_line, city, latitude, longitude, notes,
		     identity_verification_id, expires_at, created_at, updated_at)
		VALUES ($1, $2, 'pending_payment', 'unpaid', $3, 0, $4, 'KES', $5,
		        $6, $7, $8, $9, $10, $11, $12, $13, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		RETURNING id`,
		userID, storeID, subtotal, total, recipientName, recipientPhone,
		addressLine, city, input.Latitude, input.Longitude,
		strings.TrimSpace(input.Notes), eligibility.VerificationID, expiresAt,
	).Scan(&orderID)
	if err != nil {
		return Order{}, fmt.Errorf("create liquor order: %w", err)
	}
	for _, item := range items {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO liquor.order_items
			    (order_id, product_id, name_snapshot, brand_snapshot,
			     unit_price_kes, quantity, line_total_kes)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			orderID, item.ProductID, item.Name, item.Brand,
			item.UnitPriceKes, item.Quantity, item.LineTotalKes)
		if err != nil {
			return Order{}, fmt.Errorf("create liquor order item: %w", err)
		}
		result, err := tx.ExecContext(ctx, `
			UPDATE liquor.products
			SET stock_quantity = stock_quantity - $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND stock_quantity >= $2`, item.ProductID, item.Quantity)
		if err != nil {
			return Order{}, fmt.Errorf("reserve liquor stock: %w", err)
		}
		affected, _ := result.RowsAffected()
		if affected != 1 {
			return Order{}, ErrOutOfStock
		}
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit liquor order: %w", err)
	}
	return s.GetOrder(ctx, userID, orderID)
}

func (s *Service) ListMyOrders(ctx context.Context, userID string, limit, offset int) ([]Order, error) {
	limit, offset = page(limit, offset, 50)
	rows, err := s.db.QueryContext(ctx, orderSelect+`
		WHERE o.user_id = $1
		ORDER BY o.created_at DESC
		LIMIT $2 OFFSET $3`, strings.TrimSpace(userID), limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Order
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, order)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		items, err := s.loadOrderItems(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Items = items
	}
	return out, nil
}

func (s *Service) GetOrder(ctx context.Context, userID, id string) (Order, error) {
	order, err := scanOrder(s.db.QueryRowContext(ctx, orderSelect+`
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

// PayOrder debits the caller's wallet and marks the order paid in one logical
// step. The order row stays locked across the wallet RPC, so a concurrent cancel
// or expiry reaper cannot release the stock while money is moving. If the DB
// commit fails after the debit, retrying with the same order id is safe: the
// wallet debit is idempotent and the retry completes the paid transition.
func (s *Service) PayOrder(ctx context.Context, userID, id string) (Order, error) {
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if userID == "" || id == "" {
		return Order{}, fmt.Errorf("%w: user and order are required", ErrInvalidInput)
	}
	if s.wallet == nil {
		return Order{}, ErrPaymentUnavailable
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin liquor payment: %w", err)
	}
	defer tx.Rollback()

	var status, paymentStatus, currency string
	var total float64
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT status, payment_status, total_kes, currency, expires_at
		FROM liquor.orders
		WHERE id = $1 AND user_id = $2
		FOR UPDATE`, id, userID).Scan(&status, &paymentStatus, &total, &currency, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("load liquor order: %w", err)
	}
	if paymentStatus == PaymentStatusPaid {
		// Already settled; release the lock and return the stored order.
		if err := tx.Rollback(); err != nil {
			return Order{}, fmt.Errorf("release liquor order lock: %w", err)
		}
		_ = s.requestDispatch(ctx, userID, id)
		return s.GetOrder(ctx, userID, id)
	}
	if status == OrderStatusExpired {
		return Order{}, ErrOrderExpired
	}
	if status != OrderStatusPendingPayment {
		return Order{}, ErrOrderNotPayable
	}
	if !expiresAt.After(s.now().UTC()) {
		// Expire immediately instead of waiting up to a minute for the reaper.
		if err := releaseOrderStock(ctx, tx, id); err != nil {
			return Order{}, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE liquor.orders
			SET status = 'expired', cancel_reason = 'payment window expired',
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $1`, id); err != nil {
			return Order{}, fmt.Errorf("expire liquor order: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return Order{}, fmt.Errorf("commit liquor expiry: %w", err)
		}
		return Order{}, ErrOrderExpired
	}
	if total <= 0 {
		return Order{}, ErrOrderNotPayable
	}

	transactionID, err := s.wallet.Debit(ctx, userID, total, currency, "liquor", id, "liquor-order:"+id)
	if err != nil {
		if errors.Is(err, ErrInsufficientFunds) ||
			errors.Is(err, ErrPaymentUnavailable) ||
			errors.Is(err, ErrPaymentRejected) {
			return Order{}, err
		}
		return Order{}, fmt.Errorf("%w: %v", ErrPaymentRejected, err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE liquor.orders
		SET status = 'paid', payment_status = 'paid',
		    payment_transaction_id = $3, paid_at = CURRENT_TIMESTAMP,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_id = $2
		  AND status = 'pending_payment' AND payment_status = 'unpaid'`,
		id, userID, transactionID)
	if err != nil {
		return Order{}, fmt.Errorf("mark liquor order paid: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return Order{}, ErrOrderNotPayable
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit liquor payment: %w", err)
	}
	// Payment is committed first. A dispatch failure is recorded separately and
	// never turns a successful wallet debit back into an unpaid order.
	_ = s.requestDispatch(ctx, userID, id)
	return s.GetOrder(ctx, userID, id)
}

// RequestOrderDelivery retries a failed or pending dispatch handoff for a paid
// order. Dispatch cancellation is managed by dispatch-service; the liquor order
// remains paid and is never cancelled as a side effect of courier changes.
func (s *Service) RequestOrderDelivery(ctx context.Context, userID, id string) (Order, error) {
	if err := s.requestDispatch(ctx, strings.TrimSpace(userID), strings.TrimSpace(id)); err != nil {
		return Order{}, err
	}
	return s.GetOrder(ctx, userID, id)
}

func (s *Service) requestDispatch(ctx context.Context, userID, id string) error {
	if s.dispatch == nil {
		_, err := s.db.ExecContext(ctx, `
			UPDATE liquor.orders SET dispatch_status = 'failed', updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND user_id = $2 AND payment_status = 'paid'`,
			id, userID)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrDispatchUnavailable, err)
		}
		return ErrDispatchUnavailable
	}

	var order DispatchOrder
	var status, paymentStatus, dispatchStatus, dispatchDeliveryID string
	var pickupLat, pickupLng, dropoffLat, dropoffLng sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `
		SELECT o.status, o.payment_status, o.total_kes, o.currency,
		       st.merchant_id, st.name, st.latitude, st.longitude,
		       o.latitude, o.longitude, o.recipient_name,
		       o.dispatch_status, o.dispatch_delivery_id
		FROM liquor.orders o
		JOIN liquor.stores st ON st.id = o.store_id
		WHERE o.id = $1 AND o.user_id = $2`, id, userID).Scan(
		&status, &paymentStatus, &order.TotalAmount, &order.Currency,
		&order.MerchantID, &order.MerchantName, &pickupLat, &pickupLng,
		&dropoffLat, &dropoffLng, &order.RecipientName,
		&dispatchStatus, &dispatchDeliveryID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("load paid liquor order for dispatch: %w", err)
	}
	if status != OrderStatusPaid || paymentStatus != PaymentStatusPaid {
		return ErrOrderNotPayable
	}
	// A requested handoff already has a dispatch-owned delivery. Do not call
	// dispatch again on a payment replay, and never downgrade it to failed just
	// because dispatch is temporarily unreachable.
	if dispatchStatus == "requested" && strings.TrimSpace(dispatchDeliveryID) != "" {
		return nil
	}
	if !pickupLat.Valid || !pickupLng.Valid || !dropoffLat.Valid || !dropoffLng.Valid ||
		strings.TrimSpace(order.MerchantID) == "" || strings.TrimSpace(order.RecipientName) == "" {
		_, _ = s.db.ExecContext(ctx, `
			UPDATE liquor.orders SET dispatch_status = 'failed', updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND user_id = $2`, id, userID)
		return fmt.Errorf("%w: store merchant, verified recipient and pickup/dropoff coordinates are required", ErrDispatchUnavailable)
	}
	order.OrderID = id
	order.Pickup = Coordinates{Latitude: pickupLat.Float64, Longitude: pickupLng.Float64}
	order.Dropoff = Coordinates{Latitude: dropoffLat.Float64, Longitude: dropoffLng.Float64}

	result, err := s.dispatch.RequestDelivery(ctx, userID, order)
	if err != nil {
		_, updateErr := s.db.ExecContext(ctx, `
			UPDATE liquor.orders SET dispatch_status = 'failed', updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND user_id = $2 AND payment_status = 'paid'`, id, userID)
		if updateErr != nil {
			return fmt.Errorf("%w: %v (record failed handoff: %v)", ErrDispatchUnavailable, err, updateErr)
		}
		return fmt.Errorf("%w: %v", ErrDispatchUnavailable, err)
	}
	if result.DeliveryID == "" {
		_, updateErr := s.db.ExecContext(ctx, `
			UPDATE liquor.orders SET dispatch_status = 'failed', updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND user_id = $2 AND payment_status = 'paid'`, id, userID)
		if updateErr != nil {
			return fmt.Errorf("%w: dispatch returned no delivery id (record failed handoff: %v)", ErrDispatchUnavailable, updateErr)
		}
		return fmt.Errorf("%w: dispatch returned no delivery id", ErrDispatchUnavailable)
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE liquor.orders
		SET dispatch_status = 'requested', dispatch_delivery_id = $3,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_id = $2 AND payment_status = 'paid'`,
		id, userID, result.DeliveryID)
	if err != nil {
		return fmt.Errorf("save liquor dispatch handoff: %w", err)
	}
	return nil
}

func (s *Service) CancelOrder(ctx context.Context, userID, id, reason string) (Order, error) {
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin cancel order: %w", err)
	}
	defer tx.Rollback()

	var status string
	err = tx.QueryRowContext(ctx, `
		SELECT status FROM liquor.orders
		WHERE id = $1 AND user_id = $2
		FOR UPDATE`, id, userID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("load liquor order: %w", err)
	}
	if status != OrderStatusPendingPayment {
		return Order{}, ErrOrderNotCancellable
	}
	if err := releaseOrderStock(ctx, tx, id); err != nil {
		return Order{}, err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE liquor.orders
		SET status = 'cancelled', cancel_reason = $2, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, id, strings.TrimSpace(reason))
	if err != nil {
		return Order{}, fmt.Errorf("cancel liquor order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit cancel order: %w", err)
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
			SELECT id FROM liquor.orders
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
				UPDATE liquor.orders
				SET status = 'expired', cancel_reason = 'payment window expired',
				    updated_at = CURRENT_TIMESTAMP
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

func (s *Service) CreateStore(ctx context.Context, input CreateStoreInput) (Store, error) {
	name := strings.TrimSpace(input.Name)
	address := strings.TrimSpace(input.Address)
	city := strings.TrimSpace(input.City)
	if name == "" || address == "" || city == "" {
		return Store{}, fmt.Errorf("%w: name, address and city are required", ErrInvalidInput)
	}
	var store Store
	var lat, lng sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO liquor.stores
		    (merchant_id, name, description, address, city, phone,
		     latitude, longitude, image_url, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'active')
		RETURNING id, merchant_id, name, description, address, city, phone,
		          latitude, longitude, image_url, status, created_at, updated_at`,
		strings.TrimSpace(input.MerchantID), name, strings.TrimSpace(input.Description),
		address, city, strings.TrimSpace(input.Phone), input.Latitude, input.Longitude,
		strings.TrimSpace(input.ImageURL),
	).Scan(&store.ID, &store.MerchantID, &store.Name, &store.Description,
		&store.Address, &store.City, &store.Phone, &lat, &lng, &store.ImageURL,
		&store.Status, &store.CreatedAt, &store.UpdatedAt)
	if err != nil {
		return Store{}, fmt.Errorf("create liquor store: %w", err)
	}
	store.Latitude = nullableFloat(lat)
	store.Longitude = nullableFloat(lng)
	return store, nil
}

func (s *Service) CreateProduct(ctx context.Context, input CreateProductInput) (Product, error) {
	storeID := strings.TrimSpace(input.StoreID)
	categorySlug := strings.TrimSpace(input.CategorySlug)
	name := strings.TrimSpace(input.Name)
	if storeID == "" || categorySlug == "" || name == "" || input.PriceKes <= 0 || input.StockQuantity < 0 {
		return Product{}, fmt.Errorf("%w: store, category, name, a positive KES price and stock are required", ErrInvalidInput)
	}
	if input.VolumeML < 0 || (input.ABV != nil && (*input.ABV < 0 || *input.ABV > 100)) {
		return Product{}, fmt.Errorf("%w: invalid volume or ABV", ErrInvalidInput)
	}
	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status == "" {
		status = ProductStatusActive
	}
	if !validProductStatus(status) {
		return Product{}, fmt.Errorf("%w: status must be draft, active or archived", ErrInvalidInput)
	}
	var categoryID string
	err := s.db.QueryRowContext(ctx, `
		SELECT id FROM liquor.categories WHERE slug = $1 AND is_active = TRUE`,
		categorySlug).Scan(&categoryID)
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, fmt.Errorf("%w: unknown category", ErrInvalidInput)
	}
	if err != nil {
		return Product{}, err
	}
	var product Product
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO liquor.products
		    (store_id, category_id, name, brand, description, volume_ml, abv,
		     price_kes, currency, stock_quantity, image_url, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'KES', $9, $10, $11)
		RETURNING id`,
		storeID, categoryID, name, strings.TrimSpace(input.Brand),
		strings.TrimSpace(input.Description), input.VolumeML, input.ABV,
		input.PriceKes, input.StockQuantity, strings.TrimSpace(input.ImageURL), status,
	).Scan(&product.ID)
	if err != nil {
		return Product{}, fmt.Errorf("create liquor product: %w", err)
	}
	return s.productByID(ctx, product.ID)
}

func (s *Service) UpdateProductStock(ctx context.Context, input UpdateStockInput) (Product, error) {
	productID := strings.TrimSpace(input.ProductID)
	if productID == "" || input.StockQuantity < 0 {
		return Product{}, fmt.Errorf("%w: product and a non-negative stock are required", ErrInvalidInput)
	}
	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status != "" && !validProductStatus(status) {
		return Product{}, fmt.Errorf("%w: status must be draft, active or archived", ErrInvalidInput)
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE liquor.products
		SET stock_quantity = $2,
		    status = COALESCE(NULLIF($3, ''), status),
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, productID, input.StockQuantity, status)
	if err != nil {
		return Product{}, fmt.Errorf("update liquor stock: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return Product{}, ErrNotFound
	}
	return s.productByID(ctx, productID)
}

func (s *Service) loadOrderItems(ctx context.Context, orderID string) ([]OrderItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT product_id, name_snapshot, brand_snapshot, unit_price_kes,
		       quantity, line_total_kes
		FROM liquor.order_items
		WHERE order_id = $1
		ORDER BY name_snapshot ASC`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []OrderItem
	for rows.Next() {
		var item OrderItem
		if err := rows.Scan(&item.ProductID, &item.Name, &item.Brand,
			&item.UnitPriceKes, &item.Quantity, &item.LineTotalKes); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const orderSelect = `
	SELECT o.id, o.user_id, o.store_id, st.name, o.status, o.payment_status,
	       o.subtotal_kes, o.delivery_fee_kes, o.total_kes, o.currency,
	       o.recipient_name, o.recipient_phone, o.address_line, o.city,
	       o.latitude, o.longitude, o.notes, o.identity_verification_id,
	       o.cancel_reason, o.payment_transaction_id, o.paid_at,
	       o.dispatch_status, o.dispatch_delivery_id,
	       o.expires_at, o.created_at, o.updated_at
	FROM liquor.orders o
	JOIN liquor.stores st ON st.id = o.store_id`

func releaseOrderStock(ctx context.Context, tx *sql.Tx, orderID string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT product_id, quantity FROM liquor.order_items WHERE order_id = $1`, orderID)
	if err != nil {
		return fmt.Errorf("load order stock: %w", err)
	}
	defer rows.Close()
	type line struct {
		productID string
		quantity  int
	}
	var lines []line
	for rows.Next() {
		var item line
		if err := rows.Scan(&item.productID, &item.quantity); err != nil {
			return err
		}
		lines = append(lines, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range lines {
		if _, err := tx.ExecContext(ctx, `
			UPDATE liquor.products
			SET stock_quantity = stock_quantity + $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1`, item.productID, item.quantity); err != nil {
			return fmt.Errorf("release liquor stock: %w", err)
		}
	}
	return nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanStore(row scanner) (Store, error) {
	var store Store
	var lat, lng sql.NullFloat64
	err := row.Scan(&store.ID, &store.MerchantID, &store.Name, &store.Description,
		&store.Address, &store.City, &store.Phone, &lat, &lng, &store.ImageURL,
		&store.Status, &store.CreatedAt, &store.UpdatedAt)
	if err != nil {
		return Store{}, err
	}
	store.Latitude = nullableFloat(lat)
	store.Longitude = nullableFloat(lng)
	return store, nil
}

func scanProduct(row scanner) (Product, error) {
	var product Product
	var abv sql.NullFloat64
	err := row.Scan(&product.ID, &product.StoreID, &product.CategoryID,
		&product.CategorySlug, &product.Name, &product.Brand, &product.Description,
		&product.VolumeML, &abv, &product.PriceKes, &product.Currency,
		&product.StockQuantity, &product.ImageURL, &product.Status,
		&product.CreatedAt, &product.UpdatedAt)
	if err != nil {
		return Product{}, err
	}
	product.ABV = nullableFloat(abv)
	return product, nil
}

func scanOrder(row scanner) (Order, error) {
	var order Order
	var lat, lng sql.NullFloat64
	var paidAt sql.NullTime
	err := row.Scan(&order.ID, &order.UserID, &order.StoreID, &order.StoreName,
		&order.Status, &order.PaymentStatus, &order.SubtotalKes,
		&order.DeliveryFeeKes, &order.TotalKes, &order.Currency,
		&order.RecipientName, &order.RecipientPhone, &order.AddressLine,
		&order.City, &lat, &lng, &order.Notes, &order.IdentityVerificationID,
		&order.CancelReason, &order.PaymentTransactionID, &paidAt,
		&order.DispatchStatus, &order.DispatchDeliveryID,
		&order.ExpiresAt, &order.CreatedAt, &order.UpdatedAt)
	if err != nil {
		return Order{}, err
	}
	order.Latitude = nullableFloat(lat)
	order.Longitude = nullableFloat(lng)
	if paidAt.Valid {
		value := paidAt.Time
		order.PaidAt = &value
	}
	return order, nil
}

func nullableFloat(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	v := value.Float64
	return &v
}

func validProductStatus(status string) bool {
	switch status {
	case ProductStatusDraft, ProductStatusActive, ProductStatusArchived:
		return true
	default:
		return false
	}
}

func page(limit, offset, fallback int) (int, int) {
	if limit <= 0 || limit > 100 {
		limit = fallback
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}
