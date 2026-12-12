package repositories

import (
	"context"

	"carsharing/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UserRepository отвечает за работу с пользователями.
type UserRepository struct {
	db *gorm.DB
}

type UserFilter struct {
	Page      PageRequest
	Query     string
	Role      string
	Sort      string
	Direction string
}

func (r *UserRepository) Create(
	ctx context.Context,
	user *models.User,
) error {
	return normalizeError(
		r.db.WithContext(ctx).Create(user).Error,
	)
}

func (r *UserRepository) FindByID(
	ctx context.Context,
	id uint,
) (*models.User, error) {
	var user models.User

	err := r.db.WithContext(ctx).
		First(&user, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &user, nil
}

// FindByIDForUpdate блокирует запись пользователя
// до завершения текущей транзакции.
func (r *UserRepository) FindByIDForUpdate(
	ctx context.Context,
	id uint,
) (*models.User, error) {
	var user models.User

	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&user, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &user, nil
}

func (r *UserRepository) FindByEmail(
	ctx context.Context,
	email string,
) (*models.User, error) {
	var user models.User

	err := r.db.WithContext(ctx).
		Where("email = ?", email).
		First(&user).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &user, nil
}

func (r *UserRepository) ListPage(
	ctx context.Context,
	filter UserFilter,
) (*PageResult[models.User], error) {
	users := make([]models.User, 0)

	query := r.db.WithContext(ctx).
		Model(&models.User{})

	if filter.Query != "" {
		pattern := searchPattern(filter.Query)

		query = query.Where(
			"(full_name ILIKE ? OR email ILIKE ?)",
			pattern,
			pattern,
		)
	}

	if filter.Role != "" {
		query = query.Where("role = ?", filter.Role)
	}

	query, info, err := preparePage(
		query,
		filter.Page,
	)

	if err != nil {
		return nil, err
	}

	query = query.Omit("password_hash")

	query = applySort(
		query,
		map[string]string{
			"id":         "id",
			"name":       "full_name",
			"email":      "email",
			"role":       "role",
			"created_at": "created_at",
		},
		filter.Sort,
		filter.Direction,
		"id",
	).Order("id ASC")

	if err := query.Find(&users).Error; err != nil {
		return nil, normalizeError(err)
	}

	return &PageResult[models.User]{
		PageInfo: info,
		Items:    users,
	}, nil
}

func (r *UserRepository) List(
	ctx context.Context,
	filter UserFilter,
) ([]models.User, error) {
	page, err := r.ListPage(ctx, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

func (r *UserRepository) UpdateProfile(
	ctx context.Context,
	id uint,
	fullName string,
	email string,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.User{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"full_name": fullName,
			"email":     email,
		})

	return checkAffected(result)
}

func (r *UserRepository) UpdatePassword(
	ctx context.Context,
	id uint,
	passwordHash string,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.User{}).
		Where("id = ?", id).
		Update("password_hash", passwordHash)

	return checkAffected(result)
}

func (r *UserRepository) UpdateRole(
	ctx context.Context,
	id uint,
	role string,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.User{}).
		Where("id = ?", id).
		Update("role", role)

	return checkAffected(result)
}

func (r *UserRepository) Count(
	ctx context.Context,
) (int64, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.User{}).
		Count(&count).Error

	return count, normalizeError(err)
}

func (r *UserRepository) CountByRole(
	ctx context.Context,
	role string,
) (int64, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.User{}).
		Where("role = ?", role).
		Count(&count).Error

	return count, normalizeError(err)
}
