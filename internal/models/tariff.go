package models

import "time"

// Tariff представляет тарифный план сервиса каршеринга.
// Стоимость минуты хранится в копейках.
type Tariff struct {
	ID             uint   `gorm:"primaryKey"`
	Name           string `gorm:"size:100;uniqueIndex;not null"`
	Description    string `gorm:"size:500"`
	PricePerMinute int64  `gorm:"not null;check:price_per_minute > 0"`
	CreatedAt      time.Time
}
