package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Service struct {
	db     *sql.DB
	wallet PaymentSource
	hold   time.Duration
	now    func() time.Time
}

func New(db *sql.DB, wallet PaymentSource, holdMinutes int) *Service {
	if holdMinutes <= 0 {
		holdMinutes = 15
	}
	return &Service{
		db:     db,
		wallet: wallet,
		hold:   time.Duration(holdMinutes) * time.Minute,
		now:    time.Now,
	}
}

func (s *Service) ListStores(ctx context.Context, city, query string, limit, offset int) ([]Store, int, error) {
	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	city = strings.TrimSpace(city)
	query = strings.TrimSpace(query)

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, merchant_id, name, description, address, city,
		       latitude, longitude, logo_url, banner_url, rating, review_count,
		       status, created_at, updated_at
		FROM grocery.stores
		WHERE status = 'active'
		  AND ($1 = '' OR city ILIKE $1)
		  AND ($2 = '' OR name ILIKE $2 OR description ILIKE $2)
		ORDER BY rating DESC, review_count DESC, name ASC
		LIMIT $3 OFFSET $4`,
		city, wildcard(query), page.Limit, page.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	stores := make([]Store, 0)
	for rows.Next() {
		var store Store
		var latitude, longitude sql.NullFloat64
		if err := rows.Scan(
			&store.ID, &store.MerchantID, &store.Name, &store.Description,
			&store.Address, &store.City, &latitude, &longitude,
			&store.LogoURL, &store.BannerURL, &store.Rating, &store.ReviewCount,
			&store.Status, &store.CreatedAt, &store.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		store.HasLocation = latitude.Valid && longitude.Valid
		if store.HasLocation {
			store.Latitude = latitude.Float64
			store.Longitude = longitude.Float64
		}
		stores = append(stores, store)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM grocery.stores
		WHERE status = 'active'
		  AND ($1 = '' OR city ILIKE $1)
		  AND ($2 = '' OR name ILIKE $2 OR description ILIKE $2)`,
		city, wildcard(query)).Scan(&total); err != nil {
		return nil, 0, err
	}
	return stores, total, nil
}

func (s *Service) GetStore(ctx context.Context, id string) (Store, error) {
	var store Store
	var latitude, longitude sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `
		SELECT id, merchant_id, name, description, address, city,
		       latitude, longitude, logo_url, banner_url, rating, review_count,
		       status, created_at, updated_at
		FROM grocery.stores
		WHERE id = $1 AND status = 'active'`, strings.TrimSpace(id)).Scan(
		&store.ID, &store.MerchantID, &store.Name, &store.Description,
		&store.Address, &store.City, &latitude, &longitude,
		&store.LogoURL, &store.BannerURL, &store.Rating, &store.ReviewCount,
		&store.Status, &store.CreatedAt, &store.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Store{}, ErrNotFound
	}
	if err != nil {
		return Store{}, err
	}
	store.HasLocation = latitude.Valid && longitude.Valid
	if store.HasLocation {
		store.Latitude = latitude.Float64
		store.Longitude = longitude.Float64
	}
	return store, nil
}

func (s *Service) ListProducts(ctx context.Context, businessID, category, query string, limit, offset int) ([]Product, int, error) {
	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	businessID = strings.TrimSpace(businessID)
	category = strings.TrimSpace(category)
	query = strings.TrimSpace(query)

	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.store_id, p.name, p.description, p.price_kes,
		       p.currency, p.image_url, p.unit, p.stock_quantity, p.category,
		       p.is_available, p.created_at, p.updated_at
		FROM grocery.products p
		JOIN grocery.stores s ON s.id = p.store_id
		WHERE s.status = 'active' AND p.is_available AND p.stock_quantity > 0
		  AND ($1 = '' OR p.store_id::text = $1)
		  AND ($2 = '' OR p.category ILIKE $2)
		  AND ($3 = '' OR p.name ILIKE $3 OR p.description ILIKE $3)
		ORDER BY p.category, p.name
		LIMIT $4 OFFSET $5`,
		businessID, category, wildcard(query), page.Limit, page.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	products := make([]Product, 0)
	for rows.Next() {
		var product Product
		if err := rows.Scan(
			&product.ID, &product.BusinessID, &product.Name, &product.Description,
			&product.Price, &product.Currency, &product.ImageURL, &product.Unit,
			&product.StockQuantity, &product.Category, &product.IsAvailable,
			&product.CreatedAt, &product.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		products = append(products, product)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM grocery.products p
		JOIN grocery.stores s ON s.id = p.store_id
		WHERE s.status = 'active' AND p.is_available AND p.stock_quantity > 0
		  AND ($1 = '' OR p.store_id::text = $1)
		  AND ($2 = '' OR p.category ILIKE $2)
		  AND ($3 = '' OR p.name ILIKE $3 OR p.description ILIKE $3)`,
		businessID, category, wildcard(query)).Scan(&total); err != nil {
		return nil, 0, err
	}
	return products, total, nil
}

func (s *Service) GetProduct(ctx context.Context, id string) (Product, error) {
	var product Product
	err := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.store_id, p.name, p.description, p.price_kes,
		       p.currency, p.image_url, p.unit, p.stock_quantity, p.category,
		       p.is_available, p.created_at, p.updated_at
		FROM grocery.products p
		JOIN grocery.stores s ON s.id = p.store_id
		WHERE p.id = $1 AND p.is_available AND p.stock_quantity > 0 AND s.status = 'active'`,
		strings.TrimSpace(id)).Scan(
		&product.ID, &product.BusinessID, &product.Name, &product.Description,
		&product.Price, &product.Currency, &product.ImageURL, &product.Unit,
		&product.StockQuantity, &product.Category, &product.IsAvailable,
		&product.CreatedAt, &product.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return product, err
}

func (s *Service) CreateStore(ctx context.Context, input StoreInput) (Store, error) {
	input.Name = strings.TrimSpace(input.Name)
	if err := validateStore(input); err != nil {
		return Store{}, err
	}
	var latitude, longitude any
	var latitudeValue, longitudeValue sql.NullFloat64
	if input.HasLocation {
		latitude, longitude = input.Latitude, input.Longitude
	}
	var store Store
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO grocery.stores (
			id, merchant_id, name, description, address, city, latitude, longitude,
			logo_url, banner_url, status
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'active')
		RETURNING id, merchant_id, name, description, address, city,
		          latitude, longitude, logo_url, banner_url, rating, review_count,
		          status, created_at, updated_at`,
		uuid.NewString(), strings.TrimSpace(input.MerchantID), input.Name,
		strings.TrimSpace(input.Description), strings.TrimSpace(input.Address),
		strings.TrimSpace(input.City), latitude, longitude,
		strings.TrimSpace(input.LogoURL), strings.TrimSpace(input.BannerURL),
	).Scan(
		&store.ID, &store.MerchantID, &store.Name, &store.Description,
		&store.Address, &store.City, &latitudeValue, &longitudeValue,
		&store.LogoURL, &store.BannerURL, &store.Rating, &store.ReviewCount,
		&store.Status, &store.CreatedAt, &store.UpdatedAt,
	)
	if err != nil {
		return Store{}, err
	}
	store.HasLocation = latitudeValue.Valid && longitudeValue.Valid
	if store.HasLocation {
		store.Latitude = latitudeValue.Float64
		store.Longitude = longitudeValue.Float64
	}
	return store, nil
}

func (s *Service) CreateProduct(ctx context.Context, input ProductInput) (Product, error) {
	input.BusinessID = strings.TrimSpace(input.BusinessID)
	input.Name = strings.TrimSpace(input.Name)
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	if input.Currency == "" {
		input.Currency = "KES"
	}
	if err := validateProduct(input); err != nil {
		return Product{}, err
	}
	var product Product
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO grocery.products (
			id, store_id, name, description, price_kes, currency, image_url,
			unit, stock_quantity, category, is_available
		)
		SELECT $1, s.id, $3, $4, $5, $6, $7, $8, $9, $10, $11
		FROM grocery.stores s
		WHERE s.id = $2 AND s.status = 'active'
		RETURNING id, store_id, name, description, price_kes, currency,
		          image_url, unit, stock_quantity, category, is_available,
		          created_at, updated_at`,
		uuid.NewString(), input.BusinessID, input.Name, strings.TrimSpace(input.Description),
		input.Price, input.Currency, strings.TrimSpace(input.ImageURL),
		strings.TrimSpace(input.Unit), input.StockQuantity, strings.TrimSpace(input.Category),
		input.IsAvailable,
	).Scan(
		&product.ID, &product.BusinessID, &product.Name, &product.Description,
		&product.Price, &product.Currency, &product.ImageURL, &product.Unit,
		&product.StockQuantity, &product.Category, &product.IsAvailable,
		&product.CreatedAt, &product.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	return product, err
}

func wildcard(value string) string {
	if value == "" {
		return ""
	}
	return "%" + value + "%"
}
