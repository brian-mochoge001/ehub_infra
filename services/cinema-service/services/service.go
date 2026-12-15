package services

import (
	"database/sql"
	"time"
)

// Service owns the cinema domain. It is transport-agnostic: the direct HTTP
// handlers and the gRPC server both delegate here, and the gateway reaches the
// service over gRPC.
type Service struct {
	db      *sql.DB
	wallet  PaymentSource
	holdFor time.Duration
	now     func() time.Time
}

// New builds the cinema service. holdMinutes is the unpaid seat-hold window;
// values outside 1-60 fall back to 15 minutes.
func New(db *sql.DB, holdMinutes int, wallet PaymentSource) *Service {
	if holdMinutes < 1 || holdMinutes > 60 {
		holdMinutes = 15
	}
	return &Service{
		db:      db,
		wallet:  wallet,
		holdFor: time.Duration(holdMinutes) * time.Minute,
		now:     time.Now,
	}
}
