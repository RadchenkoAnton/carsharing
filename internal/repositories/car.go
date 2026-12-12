package repositories

import (
	"context"

	"carsharing/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CarRepository отвечает за работу с автопарком.
type CarRepository struct {
	db *gorm.DB
}

// CarFilter содержит параметры поиска,
// фильтрации и сортировки автомобилей.
// Цены передаются в копейках.
type CarFilter struct {
	Page      PageRequest
	Query     string
	Status    string
	ZoneID    uint
	TariffID  uint
	MinPrice  *int64
	MaxPrice  *int64
	Sort      string
	Direction string
}

func (r *CarRepository) Create(
	ctx context.Context,
	car *models.Car,
) error {
	return normalizeError(
		r.db.WithContext(ctx).
			Omit("Tariff", "Zone").
			Create(car).Error,
	)
}

func (r *CarRepository) FindByID(
	ctx context.Context,
	id uint,
) (*models.Car, error) {
	var car models.Car

	err := r.db.WithContext(ctx).
		Preload("Tariff").
		Preload("Zone").
		First(&car, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &car, nil
}

// FindByIDForUpdate блокирует автомобиль
// до завершения текущей транзакции.
func (r *CarRepository) FindByIDForUpdate(
	ctx context.Context,
	id uint,
) (*models.Car, error) {
	var car models.Car

	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Preload("Tariff").
		Preload("Zone").
		First(&car, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &car, nil
}

func (r *CarRepository) ListPage(
	ctx context.Context,
	filter CarFilter,
) (*PageResult[models.Car], error) {
	cars := make([]models.Car, 0)

	query := r.db.WithContext(ctx).
		Model(&models.Car{}).
		Joins(
			"JOIN tariffs ON tariffs.id = cars.tariff_id",
		).
		Joins(
			"JOIN zones ON zones.id = cars.zone_id",
		)

	if filter.Query != "" {
		pattern := searchPattern(filter.Query)

		query = query.Where(`
			(
				cars.brand ILIKE ?
				OR cars.model ILIKE ?
				OR cars.plate_number ILIKE ?
				OR CONCAT(cars.brand, ' ', cars.model) ILIKE ?
				OR tariffs.name ILIKE ?
				OR zones.name ILIKE ?
			)
		`,
			pattern, pattern, pattern,
			pattern, pattern, pattern,
		)
	}

	if filter.Status != "" {
		query = query.Where(
			"cars.status = ?",
			filter.Status,
		)
	}

	if filter.ZoneID != 0 {
		query = query.Where(
			"cars.zone_id = ?",
			filter.ZoneID,
		)
	}

	if filter.TariffID != 0 {
		query = query.Where(
			"cars.tariff_id = ?",
			filter.TariffID,
		)
	}

	if filter.MinPrice != nil {
		query = query.Where(
			"tariffs.price_per_minute >= ?",
			*filter.MinPrice,
		)
	}

	if filter.MaxPrice != nil {
		query = query.Where(
			"tariffs.price_per_minute <= ?",
			*filter.MaxPrice,
		)
	}

	query, info, err := preparePage(
		query,
		filter.Page,
	)

	if err != nil {
		return nil, err
	}

	query = query.
		Select("cars.*").
		Preload("Tariff").
		Preload("Zone")

	query = applySort(
		query,
		map[string]string{
			"id":     "cars.id",
			"brand":  "cars.brand",
			"model":  "cars.model",
			"year":   "cars.year",
			"price":  "tariffs.price_per_minute",
			"status": "cars.status",
			"zone":   "zones.name",
			"tariff": "tariffs.name",
		},
		filter.Sort,
		filter.Direction,
		"cars.id",
	).Order("cars.id ASC")

	if err := query.Find(&cars).Error; err != nil {
		return nil, normalizeError(err)
	}

	return &PageResult[models.Car]{
		PageInfo: info,
		Items:    cars,
	}, nil
}

func (r *CarRepository) List(
	ctx context.Context,
	filter CarFilter,
) ([]models.Car, error) {
	page, err := r.ListPage(ctx, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

func (r *CarRepository) Update(
	ctx context.Context,
	car *models.Car,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.Car{}).
		Where("id = ?", car.ID).
		Updates(map[string]interface{}{
			"brand":        car.Brand,
			"model":        car.Model,
			"plate_number": car.PlateNumber,
			"year":         car.Year,
			"tariff_id":    car.TariffID,
			"zone_id":      car.ZoneID,
			"status":       car.Status,
		})

	return checkAffected(result)
}

func (r *CarRepository) UpdateStatus(
	ctx context.Context,
	id uint,
	status string,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.Car{}).
		Where("id = ?", id).
		Update("status", status)

	return checkAffected(result)
}

func (r *CarRepository) Delete(
	ctx context.Context,
	id uint,
) error {
	result := r.db.WithContext(ctx).
		Delete(&models.Car{}, id)

	return checkAffected(result)
}

func (r *CarRepository) Count(
	ctx context.Context,
) (int64, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.Car{}).
		Count(&count).Error

	return count, normalizeError(err)
}

func (r *CarRepository) CountByStatus(
	ctx context.Context,
	status string,
) (int64, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.Car{}).
		Where("status = ?", status).
		Count(&count).Error

	return count, normalizeError(err)
}

// FindByIDForNoKeyUpdate блокирует автомобиль
// для изменения его состояния без изменения ключей.
// Метод используется внутри транзакции аренды.
func (r *CarRepository) FindByIDForNoKeyUpdate(
	ctx context.Context,
	id uint,
) (*models.Car, error) {
	var car models.Car

	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{
			Strength: "NO KEY UPDATE",
		}).
		First(&car, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &car, nil
}

// CountByTariff возвращает количество автомобилей,
// связанных с указанным тарифом.
func (r *CarRepository) CountByTariff(
	ctx context.Context,
	tariffID uint,
) (int64, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.Car{}).
		Where("tariff_id = ?", tariffID).
		Count(&count).Error

	return count, normalizeError(err)
}
