package model

import "time"

// ImageDeletion records an object to remove after its replacement is committed.
type ImageDeletion struct {
	ObjectKey string    `gorm:"primaryKey;size:160"`
	RetryAt   time.Time `gorm:"index;not null"`
}
