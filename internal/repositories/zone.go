package repositories

import (
	"context"

	"carsharing/internal/models"

	"gorm.io/gorm"
)

// ZoneRepository отвечает за работу с зонами.
type ZoneRepository struct {
	db *gorm.DB
}

type ZoneFilter struct {
	Page      PageRequest
	Query     string
	Sort      string
	Direction string
}

func (r *ZoneRepository) Create(
	ctx context.Context,
	zone *models.Zone,
) error {
	return normalizeError(
		r.db.WithContext(ctx).Create(zone).Error,
	)
}

func (r *ZoneRepository) FindByID(
	ctx context.Context,
	id uint,
) (*models.Zone, error) {
	var zone models.Zone

	err := r.db.WithContext(ctx).
		First(&zone, id).Error

	if err != nil {
		return nil, normalizeError(err)
	}

	return &zone, nil
}

func (r *ZoneRepository) ListPage(
	ctx context.Context,
	filter ZoneFilter,
) (*PageResult[models.Zone], error) {
	zones := make([]models.Zone, 0)

	query := r.db.WithContext(ctx).
		Model(&models.Zone{})

	if filter.Query != "" {
		pattern := searchPattern(filter.Query)

		query = query.Where(
			"(name ILIKE ? OR description ILIKE ?)",
			pattern,
			pattern,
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
			"id":   "id",
			"name": "name",
		},
		filter.Sort,
		filter.Direction,
		"name",
	).Order("id ASC")

	if err := query.Find(&zones).Error; err != nil {
		return nil, normalizeError(err)
	}

	return &PageResult[models.Zone]{
		PageInfo: info,
		Items:    zones,
	}, nil
}

func (r *ZoneRepository) List(
	ctx context.Context,
	filter ZoneFilter,
) ([]models.Zone, error) {
	page, err := r.ListPage(ctx, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

func (r *ZoneRepository) Update(
	ctx context.Context,
	zone *models.Zone,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.Zone{}).
		Where("id = ?", zone.ID).
		Updates(map[string]interface{}{
			"name":        zone.Name,
			"description": zone.Description,
		})

	return checkAffected(result)
}

func (r *ZoneRepository) Delete(
	ctx context.Context,
	id uint,
) error {
	result := r.db.WithContext(ctx).
		Delete(&models.Zone{}, id)

	return checkAffected(result)
}
