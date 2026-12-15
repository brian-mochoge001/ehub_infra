package db

import (
	"context"
	"database/sql"
	"fmt"
)

type DriverTask struct {
	ID           string `json:"id"`
	ServiceType  string `json:"service_type"`
	Status       string `json:"status"`
	TotalAmount  string `json:"total_amount"`
	Currency     string `json:"currency"`
	CustomerName string `json:"customer_name"`
	// Delivery-only: the merchant the parcel is collected from, the courier fee
	// and whether the merchant has marked the basket ready. Rides leave these
	// empty/true so the console can render one shape for both.
	MerchantName string `json:"merchant_name"`
	FareAmount   string `json:"fare_amount"`
	FareCurrency string `json:"fare_currency"`
	VendorReady  bool   `json:"vendor_ready"`
	// Delivery-only: food | grocery | liquor.
	Service string `json:"service"`
	// Liquor-only: the KYC-verified account holder allowed to receive the order.
	RecipientName  string `json:"recipient_name"`
	PickupLocation struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"pickup_location"`
	DropoffLocation struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"dropoff_location"`
}

func (r *DriverRepository) ActiveTasks(ctx context.Context, userID string) ([]DriverTask, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin driver task read: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_user_id', $1, true)", userID); err != nil {
		return nil, fmt.Errorf("set driver task access context: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_user_roles', 'driver', true)"); err != nil {
		return nil, fmt.Errorf("set driver task role context: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT task_id, service_type, status, total_amount, currency, customer_name,
		       merchant_name, fare_amount, fare_currency, vendor_ready, service, recipient_name,
		       pickup_latitude, pickup_longitude, dropoff_latitude, dropoff_longitude
		FROM (
			SELECT t.id AS task_id, 'ride'::text AS service_type, t.status,
			       t.total_amount::text AS total_amount, t.currency,
			       -- users has RLS enabled (a caller only sees their own row), so the
			       -- passenger's name is not visible to the driver. LEFT JOIN keeps the
			       -- task visible and we fall back to the same placeholder the delivery
			       -- branch uses.
			       COALESCE(NULLIF(u.first_name || ' ' || u.last_name, ''), 'Customer') AS customer_name,
			       ''::text AS merchant_name,
			       ''::text AS fare_amount,
			       ''::text AS fare_currency,
			       TRUE AS vendor_ready,
			       ''::text AS service,
			       ''::text AS recipient_name,
			       ST_Y(t.pickup_location::geometry) AS pickup_latitude,
			       ST_X(t.pickup_location::geometry) AS pickup_longitude,
			       ST_Y(t.dropoff_location::geometry) AS dropoff_latitude,
			       ST_X(t.dropoff_location::geometry) AS dropoff_longitude,
			       t.updated_at
			FROM taxi_trips t
			LEFT JOIN users u ON u.id = t.user_id
			WHERE (t.driver_id = $1 OR t.driver_id IN (SELECT id FROM drivers WHERE user_id = $1))
			  AND t.status IN ('accepted', 'in_transit')
			UNION ALL
			SELECT dl.id AS task_id, 'delivery'::text AS service_type, dl.status,
			       dl.total_amount::text AS total_amount, dl.currency,
			       COALESCE(NULLIF(u.first_name || ' ' || u.last_name, ''), 'Customer') AS customer_name,
			       dl.merchant_name,
			       dl.fare_amount::text AS fare_amount,
			       dl.fare_currency,
			       (dl.vendor_ready_at IS NOT NULL) AS vendor_ready,
			       dl.service,
			       COALESCE(dl.recipient_name, '') AS recipient_name,
			       ST_Y(dl.pickup_location::geometry) AS pickup_latitude,
			       ST_X(dl.pickup_location::geometry) AS pickup_longitude,
			       ST_Y(dl.dropoff_location::geometry) AS dropoff_latitude,
			       ST_X(dl.dropoff_location::geometry) AS dropoff_longitude,
			       dl.updated_at
			FROM deliveries dl
			LEFT JOIN users u ON u.id = dl.customer_id
			WHERE (dl.driver_id = $1 OR dl.driver_id IN (SELECT id FROM drivers WHERE user_id = $1))
			  AND dl.status IN ('assigned', 'picked_up', 'out_for_delivery')
		) active
		ORDER BY updated_at DESC
		LIMIT 50`, userID)
	if err != nil {
		return nil, fmt.Errorf("query active driver tasks: %w", err)
	}
	defer rows.Close()

	tasks := make([]DriverTask, 0)
	for rows.Next() {
		var task DriverTask
		var customerName sql.NullString
		var pickupLatitude, pickupLongitude, dropoffLatitude, dropoffLongitude sql.NullFloat64
		if err := rows.Scan(&task.ID, &task.ServiceType, &task.Status, &task.TotalAmount, &task.Currency, &customerName,
			&task.MerchantName, &task.FareAmount, &task.FareCurrency, &task.VendorReady,
			&task.Service, &task.RecipientName,
			&pickupLatitude, &pickupLongitude, &dropoffLatitude, &dropoffLongitude); err != nil {
			return nil, err
		}
		task.CustomerName = customerName.String
		task.PickupLocation.Latitude = pickupLatitude.Float64
		task.PickupLocation.Longitude = pickupLongitude.Float64
		task.DropoffLocation.Latitude = dropoffLatitude.Float64
		task.DropoffLocation.Longitude = dropoffLongitude.Float64
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit driver task read: %w", err)
	}
	return tasks, nil
}
