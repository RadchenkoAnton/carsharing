package services

import (
	"context"
	"errors"

	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"gorm.io/gorm"
)

// ZoneService реализует управление зонами каршеринга.
type ZoneService struct {
	db    *gorm.DB
	repos *repositories.Repositories
}

func (s *ZoneService) ListPage(
	ctx context.Context,
	actorID uint,
	filter repositories.ZoneFilter,
) (*repositories.PageResult[models.Zone], error) {
	if _, err := requireUser(
		ctx, s.repos, actorID, false, false,
	); err != nil {
		return nil, err
	}

	return s.repos.Zones.ListPage(ctx, filter)
}

func (s *ZoneService) List(
	ctx context.Context,
	actorID uint,
	filter repositories.ZoneFilter,
) ([]models.Zone, error) {
	page, err := s.ListPage(ctx, actorID, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

func (s *ZoneService) Get(
	ctx context.Context,
	actorID uint,
	id uint,
) (*models.Zone, error) {
	if _, err := requireUser(
		ctx, s.repos, actorID, false, false,
	); err != nil {
		return nil, err
	}

	return s.repos.Zones.FindByID(ctx, id)
}

// Create добавляет новую зону размещения.
func (s *ZoneService) Create(
	ctx context.Context,
	actorID uint,
	input models.Zone,
) (*models.Zone, error) {
	zone := models.Zone{
		Name:        input.Name,
		Description: input.Description,
	}

	err := withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			if err := validateZone(&zone); err != nil {
				return err
			}

			return zoneWriteError(
				repos.Zones.Create(ctx, &zone),
			)
		},
	)

	if err != nil {
		return nil, err
	}

	return &zone, nil
}

// Update изменяет сведения о зоне размещения.
func (s *ZoneService) Update(
	ctx context.Context,
	actorID uint,
	id uint,
	input models.Zone,
) error {
	return withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			zone := models.Zone{
				ID:          id,
				Name:        input.Name,
				Description: input.Description,
			}

			if err := validateZone(&zone); err != nil {
				return err
			}

			return zoneWriteError(
				repos.Zones.Update(ctx, &zone),
			)
		},
	)
}

// Delete удаляет зону при отсутствии связанных автомобилей.
func (s *ZoneService) Delete(
	ctx context.Context,
	actorID uint,
	id uint,
) error {
	return withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			return repos.Zones.Delete(ctx, id)
		},
	)
}

func zoneWriteError(err error) error {
	if errors.Is(err, repositories.ErrDuplicate) {
		validation := NewValidationError()

		validation.Add(
			"name",
			"Зона с таким названием уже существует",
		)

		return validation
	}

	return err
}
