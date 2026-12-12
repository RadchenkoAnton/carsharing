package services

import (
	"context"
	"errors"

	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"gorm.io/gorm"
)

// CarService реализует бизнес-логику автопарка.
type CarService struct {
	db    *gorm.DB
	repos *repositories.Repositories
}

// List возвращает автомобили с учётом параметров
// поиска, фильтрации и сортировки.
func (s *CarService) ListPage(
	ctx context.Context,
	actorID uint,
	filter repositories.CarFilter,
) (*repositories.PageResult[models.Car], error) {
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

	switch filter.Status {
	case "",
		models.CarAvailable,
		models.CarRented,
		models.CarMaintenance:
	default:
		validation := NewValidationError()
		validation.Add(
			"status",
			"Указан недопустимый статус автомобиля",
		)

		return nil, validation
	}

	return s.repos.Cars.ListPage(ctx, filter)
}

func (s *CarService) List(
	ctx context.Context,
	actorID uint,
	filter repositories.CarFilter,
) ([]models.Car, error) {
	page, err := s.ListPage(ctx, actorID, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

// Get возвращает подробные сведения об автомобиле.
func (s *CarService) Get(
	ctx context.Context,
	actorID uint,
	id uint,
) (*models.Car, error) {
	if _, err := requireUser(
		ctx, s.repos, actorID, false, false,
	); err != nil {
		return nil, err
	}

	return s.repos.Cars.FindByID(ctx, id)
}

// validateManualCarStatus запрещает ручную установку
// статуса активной аренды.
func validateManualCarStatus(status string) error {
	switch status {
	case models.CarAvailable, models.CarMaintenance:
		return nil
	default:
		validation := NewValidationError()

		validation.Add(
			"status",
			"Допускаются только статусы «Свободен» и «Обслуживание»",
		)

		return validation
	}
}

// validateCarReferences проверяет наличие тарифа и зоны.
func validateCarReferences(
	ctx context.Context,
	repos *repositories.Repositories,
	car *models.Car,
) error {
	validation := NewValidationError()

	if _, err := repos.Tariffs.FindByID(
		ctx, car.TariffID,
	); err != nil {
		if !errors.Is(err, repositories.ErrNotFound) {
			return err
		}

		validation.Add(
			"tariff_id",
			"Выбранный тариф не существует",
		)
	}

	if _, err := repos.Zones.FindByID(
		ctx, car.ZoneID,
	); err != nil {
		if !errors.Is(err, repositories.ErrNotFound) {
			return err
		}

		validation.Add(
			"zone_id",
			"Выбранная зона не существует",
		)
	}

	return validation.Result()
}

// Create добавляет автомобиль.
// Операция доступна только администратору.
func (s *CarService) Create(
	ctx context.Context,
	actorID uint,
	input models.Car,
) (*models.Car, error) {
	car := models.Car{
		Brand:       input.Brand,
		Model:       input.Model,
		PlateNumber: input.PlateNumber,
		Year:        input.Year,
		TariffID:    input.TariffID,
		ZoneID:      input.ZoneID,
		Status:      input.Status,
	}

	if car.Status == "" {
		car.Status = models.CarAvailable
	}

	err := withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			if err := validateCar(&car); err != nil {
				return err
			}

			if err := validateManualCarStatus(
				car.Status,
			); err != nil {
				return err
			}

			if err := validateCarReferences(
				ctx, repos, &car,
			); err != nil {
				return err
			}

			if err := repos.Cars.Create(
				ctx, &car,
			); err != nil {
				if errors.Is(
					err, repositories.ErrDuplicate,
				) {
					validation := NewValidationError()

					validation.Add(
						"plate_number",
						"Автомобиль с таким номером уже существует",
					)

					return validation
				}

				return err
			}

			return nil
		},
	)

	if err != nil {
		return nil, err
	}

	return &car, nil
}

// Update изменяет автомобиль.
// Автомобиль во время активной аренды редактировать нельзя.
func (s *CarService) Update(
	ctx context.Context,
	actorID uint,
	id uint,
	input models.Car,
) error {
	return withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			current, err := repos.Cars.FindByIDForUpdate(
				ctx, id,
			)
			if err != nil {
				return err
			}

			if current.Status == models.CarRented {
				return ErrInvalidState
			}

			if _, err := repos.Rentals.FindActiveByCar(
				ctx, id,
			); err == nil {
				return ErrInvalidState
			} else if !errors.Is(
				err, repositories.ErrNotFound,
			) {
				return err
			}

			current.Brand = input.Brand
			current.Model = input.Model
			current.PlateNumber = input.PlateNumber
			current.Year = input.Year
			current.TariffID = input.TariffID
			current.ZoneID = input.ZoneID
			current.Status = input.Status

			if err := validateCar(current); err != nil {
				return err
			}

			if err := validateManualCarStatus(
				current.Status,
			); err != nil {
				return err
			}

			if err := validateCarReferences(
				ctx, repos, current,
			); err != nil {
				return err
			}

			err = repos.Cars.Update(ctx, current)

			if errors.Is(
				err, repositories.ErrDuplicate,
			) {
				validation := NewValidationError()

				validation.Add(
					"plate_number",
					"Автомобиль с таким номером уже существует",
				)

				return validation
			}

			return err
		},
	)
}

// Delete удаляет автомобиль только при отсутствии
// связанных записей об арендах.
func (s *CarService) Delete(
	ctx context.Context,
	actorID uint,
	id uint,
) error {
	return withAdmin(
		ctx,
		s.db,
		actorID,
		func(repos *repositories.Repositories) error {
			car, err := repos.Cars.FindByIDForUpdate(
				ctx, id,
			)
			if err != nil {
				return err
			}

			if car.Status == models.CarRented {
				return ErrInvalidState
			}

			count, err := repos.Rentals.CountByCar(
				ctx, id,
			)
			if err != nil {
				return err
			}

			if count > 0 {
				return repositories.ErrReferenced
			}

			return repos.Cars.Delete(ctx, id)
		},
	)
}
