package model

import "time"

// PaymentEmail holds the receipt until SMTP accepts it.
type PaymentEmail struct {
	ID          int64     `gorm:"primaryKey"`
	PayType     int       `gorm:"not null;uniqueIndex:idx_payment_email_business,priority:1"`
	BusinessID  int64     `gorm:"not null;uniqueIndex:idx_payment_email_business,priority:2"`
	UserID      int64     `gorm:"not null"`
	Recipient   string    `gorm:"size:128;not null"`
	Payload     []byte    `gorm:"type:json;not null"`
	Attempts    int       `gorm:"not null;default:0"`
	NextAttempt time.Time `gorm:"not null;index"`
}
