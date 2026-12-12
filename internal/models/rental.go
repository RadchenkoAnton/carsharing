package models

import "time"

// Rental хранит сведения об аренде автомобиля.
// Денежные суммы хранятся в копейках.
type Rental struct {
	ID             uint       `gorm:"primaryKey"`
	UserID         uint       `gorm:"not null;index;uniqueIndex:idx_active_user,where:ended_at IS NULL"`
	User           User       `gorm:"constraint:OnUpdate:CASCADE,OnDelete:RESTRICT;"`
	CarID          uint       `gorm:"not null;index;uniqueIndex:idx_active_car,where:ended_at IS NULL"`
	Car            Car        `gorm:"constraint:OnUpdate:CASCADE,OnDelete:RESTRICT;"`
	StartedAt      time.Time  `gorm:"not null"`
	EndedAt        *time.Time `gorm:"check:chk_rentals_dates,ended_at IS NULL OR ended_at >= started_at"`
	PricePerMinute int64      `gorm:"not null;check:price_per_minute > 0"`
	TotalCost      int64      `gorm:"not null;default:0;check:total_cost >= 0"`
}
