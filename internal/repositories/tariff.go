package repositories

import (
	"context"

	"carsharing/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TariffRepository отвечает за работу с тарифами.
type TariffRepository struct {
	db *gorm.DB
}

type TariffFilter struct {
	Page      PageRequest
	Query     string
	MinPrice  *int64
	MaxPrice  *int64
	Sort      string
	Direction string
}

func (r *TariffRepository) Create(
	ctx context.Context,
	tariff *models.Tariff,
) error {
	return normalizeError(
		r.db.WithContext(ctx).Create(tariff).Error,
	)
}

func (r *TariffRepository) FindByID(
	ctx context.Context,
	id uint,
) (*models.Tariff, error) {
	var tariff models.Tariff

	err := r.db.WithContext(ctx).
		First(&tariff, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &tariff, nil
}

func (r *TariffRepository) ListPage(
	ctx context.Context,
	filter TariffFilter,
) (*PageResult[models.Tariff], error) {
	tariffs := make([]models.Tariff, 0)

	query := r.db.WithContext(ctx).
		Model(&models.Tariff{})

	if filter.Query != "" {
		pattern := searchPattern(filter.Query)

		query = query.Where(
			"(name ILIKE ? OR description ILIKE ?)",
			pattern,
			pattern,
		)
	}

	if filter.MinPrice != nil {
		query = query.Where(
			"price_per_minute >= ?",
			*filter.MinPrice,
		)
	}

	if filter.MaxPrice != nil {
		query = query.Where(
			"price_per_minute <= ?",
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

	query = applySort(
		query,
		map[string]string{
			"id":    "id",
			"name":  "name",
			"price": "price_per_minute",
		},
		filter.Sort,
		filter.Direction,
		"name",
	).Order("id ASC")

	if err := query.Find(&tariffs).Error; err != nil {
		return nil, normalizeError(err)
	}

	return &PageResult[models.Tariff]{
		PageInfo: info,
		Items:    tariffs,
	}, nil
}

func (r *TariffRepository) List(
	ctx context.Context,
	filter TariffFilter,
) ([]models.Tariff, error) {
	page, err := r.ListPage(ctx, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

func (r *TariffRepository) Update(
	ctx context.Context,
	tariff *models.Tariff,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.Tariff{}).
		Where("id = ?", tariff.ID).
		Updates(map[string]interface{}{
			"name":             tariff.Name,
			"description":      tariff.Description,
			"price_per_minute": tariff.PricePerMinute,
		})

	return checkAffected(result)
}

func (r *TariffRepository) Delete(
	ctx context.Context,
	id uint,
) error {
	result := r.db.WithContext(ctx).
		Delete(&models.Tariff{}, id)

	return checkAffected(result)
}

// FindByIDForShare получает тариф и блокирует его
// изменение до завершения текущей транзакции.
func (r *TariffRepository) FindByIDForShare(
	ctx context.Context,
	id uint,
) (*models.Tariff, error) {
	var tariff models.Tariff

	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "SHARE"}).
		First(&tariff, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &tariff, nil
}
