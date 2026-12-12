package repositories

import (
	"context"
	"time"

	"carsharing/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RentalRepository отвечает за хранение
// и получение записей об арендах.
type RentalRepository struct {
	db *gorm.DB
}

type RentalFilter struct {
	Page      PageRequest
	UserID    uint
	CarID     uint
	Query     string
	Status    string
	DateFrom  *time.Time
	DateTo    *time.Time
	Sort      string
	Direction string
}

func (r *RentalRepository) Create(
	ctx context.Context,
	rental *models.Rental,
) error {
	return normalizeError(
		r.db.WithContext(ctx).
			Omit("User", "Car").
			Create(rental).Error,
	)
}

// withDetails загружает связанные записи,
// необходимые для отображения аренды.
func (r *RentalRepository) withDetails(
	db *gorm.DB,
) *gorm.DB {
	return db.
		Preload("User", func(db *gorm.DB) *gorm.DB {
			return db.Omit("password_hash")
		}).
		Preload("Car").
		Preload("Car.Tariff").
		Preload("Car.Zone")
}

func (r *RentalRepository) FindByID(
	ctx context.Context,
	id uint,
) (*models.Rental, error) {
	var rental models.Rental

	err := r.withDetails(
		r.db.WithContext(ctx),
	).First(&rental, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &rental, nil
}

func (r *RentalRepository) FindByIDForUpdate(
	ctx context.Context,
	id uint,
) (*models.Rental, error) {
	var rental models.Rental

	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&rental, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &rental, nil
}

func (r *RentalRepository) FindActiveByUser(
	ctx context.Context,
	userID uint,
) (*models.Rental, error) {
	var rental models.Rental

	err := r.withDetails(
		r.db.WithContext(ctx),
	).
		Where(
			"user_id = ? AND ended_at IS NULL",
			userID,
		).
		First(&rental).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &rental, nil
}

func (r *RentalRepository) FindActiveByCar(
	ctx context.Context,
	carID uint,
) (*models.Rental, error) {
	var rental models.Rental

	err := r.db.WithContext(ctx).
		Where(
			"car_id = ? AND ended_at IS NULL",
			carID,
		).
		First(&rental).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &rental, nil
}

func (r *RentalRepository) ListPage(
	ctx context.Context,
	filter RentalFilter,
) (*PageResult[models.Rental], error) {
	rentals := make([]models.Rental, 0)

	query := r.db.WithContext(ctx).
		Model(&models.Rental{}).
		Joins("JOIN cars ON cars.id = rentals.car_id").
		Joins("JOIN users ON users.id = rentals.user_id")

	if filter.UserID != 0 {
		query = query.Where(
			"rentals.user_id = ?",
			filter.UserID,
		)
	}

	if filter.CarID != 0 {
		query = query.Where(
			"rentals.car_id = ?",
			filter.CarID,
		)
	}

	if filter.Query != "" {
		pattern := searchPattern(filter.Query)

		query = query.Where(`
			(
				cars.brand ILIKE ?
				OR cars.model ILIKE ?
				OR cars.plate_number ILIKE ?
				OR CONCAT(cars.brand, ' ', cars.model) ILIKE ?
				OR users.full_name ILIKE ?
				OR users.email ILIKE ?
			)
		`,
			pattern, pattern, pattern,
			pattern, pattern, pattern,
		)
	}

	switch filter.Status {
	case "active":
		query = query.Where(
			"rentals.ended_at IS NULL",
		)
	case "completed":
		query = query.Where(
			"rentals.ended_at IS NOT NULL",
		)
	}

	if filter.DateFrom != nil {
		query = query.Where(
			"rentals.started_at >= ?",
			*filter.DateFrom,
		)
	}

	if filter.DateTo != nil {
		query = query.Where(
			"rentals.started_at < ?",
			*filter.DateTo,
		)
	}

	query, info, err := preparePage(
		query,
		filter.Page,
	)

	if err != nil {
		return nil, err
	}

	query = query.Select("rentals.*")
	query = r.withDetails(query)

	sortField := filter.Sort
	direction := filter.Direction

	if sortField == "" {
		sortField = "started_at"
		direction = "desc"
	}

	query = applySort(
		query,
		map[string]string{
			"id":         "rentals.id",
			"started_at": "rentals.started_at",
			"ended_at":   "rentals.ended_at",
			"cost":       "rentals.total_cost",
			"price":      "rentals.price_per_minute",
			"car":        "cars.brand",
			"user":       "users.full_name",
		},
		sortField,
		direction,
		"rentals.started_at",
	).Order("rentals.id DESC")

	if err := query.Find(&rentals).Error; err != nil {
		return nil, normalizeError(err)
	}

	return &PageResult[models.Rental]{
		PageInfo: info,
		Items:    rentals,
	}, nil
}

func (r *RentalRepository) List(
	ctx context.Context,
	filter RentalFilter,
) ([]models.Rental, error) {
	page, err := r.ListPage(ctx, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

// Finish сохраняет время завершения
// и итоговую стоимость активной аренды.
func (r *RentalRepository) Finish(
	ctx context.Context,
	id uint,
	endedAt time.Time,
	totalCost int64,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.Rental{}).
		Where(
			"id = ? AND ended_at IS NULL",
			id,
		).
		Updates(map[string]interface{}{
			"ended_at":   endedAt,
			"total_cost": totalCost,
		})

	return checkAffected(result)
}

func (r *RentalRepository) Count(
	ctx context.Context,
) (int64, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.Rental{}).
		Count(&count).Error

	return count, normalizeError(err)
}

func (r *RentalRepository) CountByCar(
	ctx context.Context,
	carID uint,
) (int64, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.Rental{}).
		Where("car_id = ?", carID).
		Count(&count).Error

	return count, normalizeError(err)
}
