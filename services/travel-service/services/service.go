package services

import (
	"database/sql"
	"time"
)

type Service struct {
	db      *sql.DB
	wallet  PaymentSource
	holdFor time.Duration
	now     func() time.Time
}

func New(db *sql.DB, holdMinutes int, wallet PaymentSource) *Service {
	if holdMinutes <= 0 {
		holdMinutes = 15
	}
	return &Service{
		db:      db,
		wallet:  wallet,
		holdFor: time.Duration(holdMinutes) * time.Minute,
		now:     time.Now,
	}
}
