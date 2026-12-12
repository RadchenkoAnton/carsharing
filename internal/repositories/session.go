package repositories

import (
	"context"
	"time"

	"carsharing/internal/models"

	"gorm.io/gorm"
)

// SessionRepository отвечает за хранение
// и удаление сессий авторизации.
type SessionRepository struct {
	db *gorm.DB
}

func (r *SessionRepository) Create(
	ctx context.Context,
	session *models.Session,
) error {
	return normalizeError(
		r.db.WithContext(ctx).
			Omit("User").
			Create(session).Error,
	)
}

// FindByTokenHash возвращает только действующую сессию.
// Данные пользователя загружаются из базы при каждом
// обращении, поэтому изменение роли учитывается сразу.
func (r *SessionRepository) FindByTokenHash(
	ctx context.Context,
	tokenHash string,
	now time.Time,
) (*models.Session, error) {
	var session models.Session

	err := r.db.WithContext(ctx).
		Preload("User", func(db *gorm.DB) *gorm.DB {
			return db.Omit("password_hash")
		}).
		Where(
			"token_hash = ? AND expires_at > ?",
			tokenHash,
			now,
		).
		First(&session).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &session, nil
}

func (r *SessionRepository) DeleteByTokenHash(
	ctx context.Context,
	tokenHash string,
) error {
	err := r.db.WithContext(ctx).
		Where("token_hash = ?", tokenHash).
		Delete(&models.Session{}).Error

	return normalizeError(err)
}

func (r *SessionRepository) DeleteByUser(
	ctx context.Context,
	userID uint,
) error {
	err := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Delete(&models.Session{}).Error

	return normalizeError(err)
}

// DeleteExpired удаляет сессии с истёкшим сроком.
func (r *SessionRepository) DeleteExpired(
	ctx context.Context,
	now time.Time,
) error {
	err := r.db.WithContext(ctx).
		Where("expires_at <= ?", now).
		Delete(&models.Session{}).Error

	return normalizeError(err)
}
