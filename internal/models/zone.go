package models

import "time"

// Zone представляет район размещения автомобилей.
type Zone struct {
	ID          uint   `gorm:"primaryKey"`
	Name        string `gorm:"size:100;uniqueIndex;not null"`
	Description string `gorm:"size:500"`
	CreatedAt   time.Time
}
