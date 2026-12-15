package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

type Service struct {
	db       *sql.DB
	wallet   PaymentSource
	dispatch DeliverySource
	hold     time.Duration
	now      func() time.Time
}

func New(db *sql.DB, wallet PaymentSource, dispatch DeliverySource, hold time.Duration) *Service {
	if hold <= 0 {
		hold = 15 * time.Minute
	}
	return &Service{db: db, wallet: wallet, dispatch: dispatch, hold: hold, now: time.Now}
}

func (s *Service) ListRestaurants(ctx context.Context, city, query string, limit, offset int) ([]Restaurant, int, error) {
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
		FROM food.restaurants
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

	restaurants := make([]Restaurant, 0)
	for rows.Next() {
		var restaurant Restaurant
		var latitude, longitude sql.NullFloat64
		if err := rows.Scan(
			&restaurant.ID, &restaurant.MerchantID, &restaurant.Name, &restaurant.Description,
			&restaurant.Address, &restaurant.City, &latitude, &longitude,
			&restaurant.LogoURL, &restaurant.BannerURL, &restaurant.Rating, &restaurant.ReviewCount,
			&restaurant.Status, &restaurant.CreatedAt, &restaurant.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		restaurant.HasLocation = latitude.Valid && longitude.Valid
		if restaurant.HasLocation {
			restaurant.Latitude = latitude.Float64
			restaurant.Longitude = longitude.Float64
		}
		restaurants = append(restaurants, restaurant)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM food.restaurants
		WHERE status = 'active'
		  AND ($1 = '' OR city ILIKE $1)
		  AND ($2 = '' OR name ILIKE $2 OR description ILIKE $2)`,
		city, wildcard(query)).Scan(&total); err != nil {
		return nil, 0, err
	}
	return restaurants, total, nil
}

func (s *Service) GetRestaurant(ctx context.Context, id string) (Restaurant, error) {
	var restaurant Restaurant
	var latitude, longitude sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `
		SELECT id, merchant_id, name, description, address, city,
		       latitude, longitude, logo_url, banner_url, rating, review_count,
		       status, created_at, updated_at
		FROM food.restaurants
		WHERE id = $1 AND status = 'active'`, strings.TrimSpace(id)).Scan(
		&restaurant.ID, &restaurant.MerchantID, &restaurant.Name, &restaurant.Description,
		&restaurant.Address, &restaurant.City, &latitude, &longitude,
		&restaurant.LogoURL, &restaurant.BannerURL, &restaurant.Rating, &restaurant.ReviewCount,
		&restaurant.Status, &restaurant.CreatedAt, &restaurant.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Restaurant{}, ErrNotFound
	}
	if err != nil {
		return Restaurant{}, err
	}
	restaurant.HasLocation = latitude.Valid && longitude.Valid
	if restaurant.HasLocation {
		restaurant.Latitude = latitude.Float64
		restaurant.Longitude = longitude.Float64
	}
	return restaurant, nil
}

func (s *Service) ListMenuItems(ctx context.Context, businessID, category, query string, limit, offset int) ([]MenuItem, int, error) {
	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	businessID = strings.TrimSpace(businessID)
	category = strings.TrimSpace(category)
	query = strings.TrimSpace(query)

	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.restaurant_id, r.name, i.name, i.description, i.price_kes,
		       i.currency, i.category, i.image_urls, i.is_available, i.stock_quantity,
		       i.created_at, i.updated_at
		FROM food.menu_items i
		JOIN food.restaurants r ON r.id = i.restaurant_id
		WHERE r.status = 'active' AND i.is_available
		  AND ($1 = '' OR i.restaurant_id::text = $1)
		  AND ($2 = '' OR i.category ILIKE $2)
		  AND ($3 = '' OR i.name ILIKE $3 OR i.description ILIKE $3)
		ORDER BY i.category, i.name
		LIMIT $4 OFFSET $5`,
		businessID, category, wildcard(query), page.Limit, page.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]MenuItem, 0)
	for rows.Next() {
		var item MenuItem
		var imageURLs pq.StringArray
		if err := rows.Scan(
			&item.ID, &item.BusinessID, &item.RestaurantName, &item.Name, &item.Description, &item.Price,
			&item.Currency, &item.Category, &imageURLs, &item.IsAvailable,
			&item.StockQuantity,
			&item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		item.ImageURLs = []string(imageURLs)
		if item.ImageURLs == nil {
			item.ImageURLs = []string{}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM food.menu_items i
		JOIN food.restaurants r ON r.id = i.restaurant_id
		WHERE r.status = 'active' AND i.is_available
		  AND ($1 = '' OR i.restaurant_id::text = $1)
		  AND ($2 = '' OR i.category ILIKE $2)
		  AND ($3 = '' OR i.name ILIKE $3 OR i.description ILIKE $3)`,
		businessID, category, wildcard(query)).Scan(&total); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *Service) GetMenuItem(ctx context.Context, id string) (MenuItem, error) {
	var item MenuItem
	var imageURLs pq.StringArray
	err := s.db.QueryRowContext(ctx, `
		SELECT i.id, i.restaurant_id, r.name, i.name, i.description, i.price_kes,
		       i.currency, i.category, i.image_urls, i.is_available, i.stock_quantity,
		       i.created_at, i.updated_at
		FROM food.menu_items i
		JOIN food.restaurants r ON r.id = i.restaurant_id
		WHERE i.id = $1 AND i.is_available AND r.status = 'active'`, strings.TrimSpace(id)).Scan(
		&item.ID, &item.BusinessID, &item.RestaurantName, &item.Name, &item.Description, &item.Price,
		&item.Currency, &item.Category, &imageURLs, &item.IsAvailable,
		&item.StockQuantity,
		&item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return MenuItem{}, ErrNotFound
	}
	if err != nil {
		return MenuItem{}, err
	}
	item.ImageURLs = []string(imageURLs)
	return item, nil
}

func (s *Service) CreateRestaurant(ctx context.Context, input RestaurantInput) (Restaurant, error) {
	input.Name = strings.TrimSpace(input.Name)
	if err := validateRestaurant(input); err != nil {
		return Restaurant{}, err
	}
	var latitude, longitude any
	var latitudeValue, longitudeValue sql.NullFloat64
	if input.HasLocation {
		latitude, longitude = input.Latitude, input.Longitude
	}
	var restaurant Restaurant
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO food.restaurants (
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
		&restaurant.ID, &restaurant.MerchantID, &restaurant.Name, &restaurant.Description,
		&restaurant.Address, &restaurant.City, &latitudeValue, &longitudeValue,
		&restaurant.LogoURL, &restaurant.BannerURL, &restaurant.Rating, &restaurant.ReviewCount,
		&restaurant.Status, &restaurant.CreatedAt, &restaurant.UpdatedAt,
	)
	if err != nil {
		return Restaurant{}, err
	}
	restaurant.HasLocation = latitudeValue.Valid && longitudeValue.Valid
	if restaurant.HasLocation {
		restaurant.Latitude = latitudeValue.Float64
		restaurant.Longitude = longitudeValue.Float64
	}
	return restaurant, nil
}

func (s *Service) CreateMenuItem(ctx context.Context, input MenuItemInput) (MenuItem, error) {
	input.BusinessID = strings.TrimSpace(input.BusinessID)
	input.Name = strings.TrimSpace(input.Name)
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	if input.Currency == "" {
		input.Currency = "KES"
	}
	if err := validateMenuItem(input); err != nil {
		return MenuItem{}, err
	}
	if input.ImageURLs == nil {
		input.ImageURLs = []string{}
	}
	var restaurantName string
	if err := s.db.QueryRowContext(ctx,
		`SELECT name FROM food.restaurants WHERE id = $1 AND status = 'active'`,
		input.BusinessID).Scan(&restaurantName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MenuItem{}, ErrNotFound
		}
		return MenuItem{}, err
	}
	var item MenuItem
	var imageURLs pq.StringArray
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO food.menu_items (
			id, restaurant_id, name, description, price_kes, currency, category, image_urls,
			is_available, stock_quantity
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, restaurant_id, name, description, price_kes, currency,
		          category, image_urls, is_available, stock_quantity, created_at, updated_at`,
		uuid.NewString(), input.BusinessID, input.Name, strings.TrimSpace(input.Description),
		input.Price, input.Currency, strings.TrimSpace(input.Category), pq.Array(input.ImageURLs),
		input.IsAvailable, input.StockQuantity,
	).Scan(
		&item.ID, &item.BusinessID, &item.Name, &item.Description, &item.Price,
		&item.Currency, &item.Category, &imageURLs, &item.IsAvailable, &item.StockQuantity,
		&item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return MenuItem{}, ErrNotFound
	}
	if err != nil {
		return MenuItem{}, err
	}
	item.ImageURLs = []string(imageURLs)
	item.RestaurantName = restaurantName
	return item, nil
}

func wildcard(value string) string {
	if value == "" {
		return ""
	}
	return "%" + value + "%"
}
