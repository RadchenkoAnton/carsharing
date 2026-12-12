package models

import "time"

const (
	CarAvailable   = "available"
	CarRented      = "rented"
	CarMaintenance = "maintenance"
)

// Car представляет автомобиль автопарка.
// Тариф и зона размещения являются связанными сущностями.
type Car struct {
	ID          uint   `gorm:"primaryKey"`
	Brand       string `gorm:"size:100;not null"`
	Model       string `gorm:"size:100;not null"`
	PlateNumber string `gorm:"size:20;uniqueIndex;not null"`
	Year        int    `gorm:"not null;check:year >= 1900"`

	TariffID uint   `gorm:"not null;index"`
	Tariff   Tariff `gorm:"constraint:OnUpdate:CASCADE,OnDelete:RESTRICT;"`

	ZoneID uint `gorm:"not null;index"`
	Zone   Zone `gorm:"constraint:OnUpdate:CASCADE,OnDelete:RESTRICT;"`

	Status    string `gorm:"size:20;not null;default:available;check:status IN ('available','rented','maintenance')"`
	CreatedAt time.Time
}
