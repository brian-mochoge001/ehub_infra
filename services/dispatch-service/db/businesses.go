package db

import (
	"context"
	"database/sql"
	"fmt"
)

type NearbyBusiness struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	LogoURL     *string `json:"logo_url"`
	BannerURL   *string `json:"banner_url"`
	PhoneNumber *string `json:"phone_number"`
	Miniservice string  `json:"miniservice_type"`
	Rating      string  `json:"rating"`
	ReviewCount int32   `json:"review_count"`
	City        *string `json:"city"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	DistanceM   float64 `json:"distance_meters"`
}

type BusinessRepository struct{ conn *sql.DB }

func NewBusinessRepository(conn *sql.DB) *BusinessRepository {
	return &BusinessRepository{conn: conn}
}

func (r *BusinessRepository) NearbyBusinesses(ctx context.Context, latitude, longitude, radiusMeters float64, serviceType string, limit int) ([]NearbyBusiness, error) {
	rows, err := r.conn.QueryContext(ctx, `
		SELECT b.id, b.name, b.description, b.logo_url, b.banner_url, b.phone_number,
		       b.miniservice_type, COALESCE(b.rating, 0)::text, COALESCE(b.review_count, 0), a.city,
		       a.latitude::float8, a.longitude::float8,
		       2 * 6371000 * ASIN(SQRT(LEAST(1,
		           POWER(SIN(RADIANS(a.latitude::float8 - $1) / 2), 2) +
		           COS(RADIANS($1)) * COS(RADIANS(a.latitude::float8)) *
		           POWER(SIN(RADIANS(a.longitude::float8 - $2) / 2), 2)))) AS distance_meters
		FROM businesses b
		JOIN addresses a ON a.id = b.address_id
		WHERE b.is_active = TRUE
		  AND b.verification_status = 'approved'
		  AND b.miniservice_type = $3
		  AND a.latitude IS NOT NULL AND a.longitude IS NOT NULL
		  AND 2 * 6371000 * ASIN(SQRT(LEAST(1,
		      POWER(SIN(RADIANS(a.latitude::float8 - $1) / 2), 2) +
		      COS(RADIANS($1)) * COS(RADIANS(a.latitude::float8)) *
		      POWER(SIN(RADIANS(a.longitude::float8 - $2) / 2), 2)))) <= $4
		ORDER BY distance_meters ASC
		LIMIT $5`, latitude, longitude, serviceType, radiusMeters, limit)
	if err != nil {
		return nil, fmt.Errorf("query nearby businesses: %w", err)
	}
	defer rows.Close()

	businesses := make([]NearbyBusiness, 0)
	for rows.Next() {
		var business NearbyBusiness
		var description, logoURL, bannerURL, phoneNumber, city sql.NullString
		if err := rows.Scan(
			&business.ID, &business.Name, &description, &logoURL, &bannerURL, &phoneNumber,
			&business.Miniservice, &business.Rating, &business.ReviewCount, &city,
			&business.Latitude, &business.Longitude, &business.DistanceM,
		); err != nil {
			return nil, err
		}
		business.Description = nullableString(description)
		business.LogoURL = nullableString(logoURL)
		business.BannerURL = nullableString(bannerURL)
		business.PhoneNumber = nullableString(phoneNumber)
		business.City = nullableString(city)
		businesses = append(businesses, business)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return businesses, nil
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return &value.String
}
