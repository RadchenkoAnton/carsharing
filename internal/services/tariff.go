package services

import (
	"context"
	"errors"

	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"gorm.io/gorm"
)

// TariffService реализует управление тарифными планами.
type TariffService struct {
	db    *gorm.DB
	repos *repositories.Repositories
}

func (s *TariffService) ListPage(
	ctx context.Context,
	actorID uint,
	filter repositories.TariffFilter,
) (*repositories.PageResult[models.Tariff], error) {
	if _, err := requireUser(
		ctx, s.repos, actorID, false, false,
	); err != nil {
		return nil, err
	}

	if err := validatePriceRange(
		filter.MinPrice,
		filter.MaxPrice,
	); err != nil {
		return nil, err
	}

	return s.repos.Tariffs.ListPage(ctx, filter)
}

func (s *TariffService) List(
	ctx context.Context,
	actorID uint,
	filter repositories.TariffFilter,
) ([]models.Tariff, error) {
	page, err := s.ListPage(ctx, actorID, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

func (s *TariffService) Get(
	ctx context.Context,
	actorID uint,
	id uint,
) (*models.Tariff, error) {
	if _, err := requireUser(
		ctx, s.repos, actorID, false, false,
	); err != nil {
		return nil, err
	}

	return s.repos.Tariffs.FindByID(ctx, id)
}

// Create создаёт новый тарифный план.
func (s *TariffService) Create(
	ctx context.Context,
	actorID uint,
	input models.Tariff,
) (*models.Tariff, error) {
	tariff := models.Tariff{
		Name:           input.Name,
		Description:    input.Description,
		PricePerMinute: input.PricePerMinute,
	}

	err := withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			if err := validateTariff(
				&tariff,
			); err != nil {
				return err
			}

			return tariffWriteError(
				repos.Tariffs.Create(ctx, &tariff),
			)
		},
	)

	if err != nil {
		return nil, err
	}

	return &tariff, nil
}

// Update изменяет тариф.
// Исторические цены уже созданных аренд не изменяются.
func (s *TariffService) Update(
	ctx context.Context,
	actorID uint,
	id uint,
	input models.Tariff,
) error {
	return withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			tariff := models.Tariff{
				ID:             id,
				Name:           input.Name,
				Description:    input.Description,
				PricePerMinute: input.PricePerMinute,
			}

			if err := validateTariff(
				&tariff,
			); err != nil {
				return err
			}

			return tariffWriteError(
				repos.Tariffs.Update(ctx, &tariff),
			)
		},
	)
}

// Delete удаляет неиспользуемый тариф.
// Предварительная проверка уменьшает риск конфликтов
// блокировок с конкурентными операциями аренды.
// Внешний ключ остаётся окончательной защитой.
func (s *TariffService) Delete(
	ctx context.Context,
	actorID uint,
	id uint,
) error {
	return withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			if id == 0 {
				return repositories.ErrNotFound
			}

			count, err := repos.Cars.CountByTariff(
				ctx, id,
			)
			if err != nil {
				return err
			}

			if count > 0 {
				return repositories.ErrReferenced
			}

			return repos.Tariffs.Delete(ctx, id)
		},
	)
}

func tariffWriteError(err error) error {
	if errors.Is(err, repositories.ErrDuplicate) {
		validation := NewValidationError()

		validation.Add(
			"name",
			"Тариф с таким названием уже существует",
		)

		return validation
	}

	return err
}
