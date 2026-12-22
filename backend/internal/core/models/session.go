package models

import "time"

// Session is a login. Deleting the row logs it out.
type Session struct {
	ID        uint `gorm:"primaryKey"`
	CreatedAt time.Time
	VendorID  uint      `gorm:"not null;index"`
	ExpiresAt time.Time `gorm:"not null;index"`
}
