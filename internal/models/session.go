package models

import "time"

// Session хранит данные авторизованной сессии.
// В базе сохраняется хеш токена, а не сам токен.
type Session struct {
	ID        uint      `gorm:"primaryKey"`
	UserID    uint      `gorm:"not null;index"`
	User      User      `gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	TokenHash string    `gorm:"size:64;uniqueIndex;not null" json:"-"`
	CSRFToken string    `gorm:"size:64;not null" json:"-"`
	ExpiresAt time.Time `gorm:"not null;index"`
	CreatedAt time.Time
}
