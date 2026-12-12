package services

import (
	"context"
	"errors"
	"time"

	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"gorm.io/gorm"
)

// RentalService реализует бизнес-логику
// начала и завершения аренды автомобилей.
type RentalService struct {
	db    *gorm.DB
	repos *repositories.Repositories
}

// CalculateRentalCost рассчитывает оплачиваемые минуты
// и итоговую стоимость аренды в копейках.
// Длительность округляется вверх до целой минуты.
// Минимальная оплачиваемая длительность — одна минута.
func CalculateRentalCost(
	startedAt time.Time,
	endedAt time.Time,
	pricePerMinute int64,
) (int64, int64, error) {
	if startedAt.IsZero() ||
		endedAt.IsZero() ||
		endedAt.Before(startedAt) ||
		pricePerMinute <= 0 {
		return 0, 0, ErrInvalidState
	}

	duration := endedAt.Sub(startedAt)

	// Защита от выхода длительности за диапазон
	// представления типа time.Duration.
	if startedAt.Add(duration).Before(endedAt) {
		return 0, 0, ErrInvalidState
	}

	minutes := int64(duration / time.Minute)

	if duration%time.Minute != 0 {
		minutes++
	}

	if minutes == 0 {
		minutes = 1
	}

	const maxInt64 = int64(1<<63 - 1)

	// Предотвращаем переполнение при умножении.
	if minutes > maxInt64/pricePerMinute {
		return 0, 0, ErrInvalidState
	}

	return minutes, minutes * pricePerMinute, nil
}

// requireClient проверяет роль клиента.
// При lock=true метод должен вызываться в транзакции.
func requireClient(
	ctx context.Context,
	repos *repositories.Repositories,
	userID uint,
	lock bool,
) (*models.User, error) {
	user, err := requireUser(
		ctx, repos, userID, false, lock,
	)
	if err != nil {
		return nil, err
	}

	if user.Role != models.RoleUser {
		return nil, ErrForbidden
	}

	return user, nil
}

// Start начинает аренду доступного автомобиля.
// Запись аренды и статус автомобиля изменяются атомарно.
func (s *RentalService) Start(
	ctx context.Context,
	actorID uint,
	carID uint,
) (*models.Rental, error) {
	var rental models.Rental

	err := withTransaction(
		ctx,
		s.db,
		func(repos *repositories.Repositories) error {
			// Единый порядок блокировок:
			// пользователь, автомобиль, тариф.
			user, err := requireClient(
				ctx, repos, actorID, true,
			)
			if err != nil {
				return err
			}

			if carID == 0 {
				return repositories.ErrNotFound
			}

			if _, err := repos.Rentals.FindActiveByUser(
				ctx, user.ID,
			); err == nil {
				return ErrActiveRental
			} else if !errors.Is(
				err, repositories.ErrNotFound,
			) {
				return err
			}

			car, err := repos.Cars.FindByIDForNoKeyUpdate(
				ctx, carID,
			)
			if err != nil {
				return err
			}

			if car.Status != models.CarAvailable {
				return ErrCarUnavailable
			}

			// Дополнительная проверка согласованности
			// статуса и фактических записей аренды.
			if _, err := repos.Rentals.FindActiveByCar(
				ctx, car.ID,
			); err == nil {
				return ErrCarUnavailable
			} else if !errors.Is(
				err, repositories.ErrNotFound,
			) {
				return err
			}

			// Получаем актуальную цену после блокировки
			// автомобиля и защищаем тариф от изменения
			// до завершения транзакции.
			tariff, err := repos.Tariffs.FindByIDForShare(
				ctx, car.TariffID,
			)
			if err != nil {
				return err
			}

			if tariff.PricePerMinute <= 0 ||
				tariff.PricePerMinute > MaxPricePerMinute {
				return ErrInvalidState
			}

			now := time.Now().UTC().
				Truncate(time.Microsecond)

			rental = models.Rental{
				UserID:         user.ID,
				CarID:          car.ID,
				StartedAt:      now,
				PricePerMinute: tariff.PricePerMinute,
				TotalCost:      0,
			}

			if err := repos.Rentals.Create(
				ctx, &rental,
			); err != nil {
				// Частичные уникальные индексы остаются
				// дополнительной защитой от конфликтов.
				if errors.Is(
					err, repositories.ErrDuplicate,
				) {
					return ErrInvalidState
				}

				return err
			}

			return repos.Cars.UpdateStatus(
				ctx,
				car.ID,
				models.CarRented,
			)
		},
	)

	if err != nil {
		return nil, err
	}

	return &rental, nil
}

// Finish завершает собственную активную аренду.
// Стоимость рассчитывается по сохранённому тарифу,
// действовавшему на момент начала поездки.
func (s *RentalService) Finish(
	ctx context.Context,
	actorID uint,
	rentalID uint,
) (*models.Rental, error) {
	var result models.Rental

	err := withTransaction(
		ctx,
		s.db,
		func(repos *repositories.Repositories) error {
			user, err := requireClient(
				ctx, repos, actorID, true,
			)
			if err != nil {
				return err
			}

			if rentalID == 0 {
				return repositories.ErrNotFound
			}

			// Сначала получаем сведения об аренде,
			// чтобы определить автомобиль и владельца.
			initial, err := repos.Rentals.FindByID(
				ctx, rentalID,
			)
			if err != nil {
				return err
			}

			if initial.UserID != user.ID {
				return repositories.ErrNotFound
			}

			if initial.EndedAt != nil {
				return ErrRentalCompleted
			}

			// Соблюдаем порядок блокировок:
			// пользователь, автомобиль, аренда.
			car, err := repos.Cars.FindByIDForNoKeyUpdate(
				ctx, initial.CarID,
			)
			if err != nil {
				return err
			}

			rental, err := repos.Rentals.FindByIDForUpdate(
				ctx, rentalID,
			)
			if err != nil {
				return err
			}

			if rental.UserID != user.ID {
				return repositories.ErrNotFound
			}

			if rental.CarID != car.ID {
				return ErrInvalidState
			}

			if rental.EndedAt != nil {
				return ErrRentalCompleted
			}

			if car.Status != models.CarRented {
				return ErrInvalidState
			}

			now := time.Now().UTC().
				Truncate(time.Microsecond)

			_, cost, err := CalculateRentalCost(
				rental.StartedAt,
				now,
				rental.PricePerMinute,
			)
			if err != nil {
				return err
			}

			if err := repos.Rentals.Finish(
				ctx,
				rental.ID,
				now,
				cost,
			); err != nil {
				return err
			}

			if err := repos.Cars.UpdateStatus(
				ctx,
				car.ID,
				models.CarAvailable,
			); err != nil {
				return err
			}

			rental.EndedAt = &now
			rental.TotalCost = cost

			result = *rental

			return nil
		},
	)

	if err != nil {
		return nil, err
	}

	return &result, nil
}

// Active возвращает активную аренду клиента.
// Если активной аренды нет, возвращаются nil, nil.
func (s *RentalService) Active(
	ctx context.Context,
	actorID uint,
) (*models.Rental, error) {
	user, err := requireClient(
		ctx, s.repos, actorID, false,
	)
	if err != nil {
		return nil, err
	}

	rental, err := s.repos.Rentals.FindActiveByUser(
		ctx, user.ID,
	)

	if errors.Is(err, repositories.ErrNotFound) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	return rental, nil
}

// Get возвращает сведения об аренде.
// Клиент может получить только собственную аренду.
// Администратор может просматривать все аренды.
func (s *RentalService) Get(
	ctx context.Context,
	actorID uint,
	rentalID uint,
) (*models.Rental, error) {
	user, err := requireUser(
		ctx, s.repos, actorID, false, false,
	)
	if err != nil {
		return nil, err
	}

	if rentalID == 0 {
		return nil, repositories.ErrNotFound
	}

	rental, err := s.repos.Rentals.FindByID(
		ctx, rentalID,
	)
	if err != nil {
		return nil, err
	}

	if user.Role == models.RoleUser &&
		rental.UserID != user.ID {
		return nil, repositories.ErrNotFound
	}

	return rental, nil
}

// validateRentalFilter проверяет параметры
// фильтрации истории аренд.
func validateRentalFilter(
	filter repositories.RentalFilter,
) error {
	validation := NewValidationError()

	switch filter.Status {
	case "", "active", "completed":
	default:
		validation.Add(
			"status",
			"Указан недопустимый статус аренды",
		)
	}

	if filter.DateFrom != nil &&
		filter.DateTo != nil &&
		!filter.DateFrom.Before(*filter.DateTo) {
		validation.Add(
			"date_to",
			"Конец периода должен быть позже начала",
		)
	}

	return validation.Result()
}

// List возвращает историю аренд.
// Ограничение по пользователю для роли USER
// устанавливается на сервере принудительно.
func (s *RentalService) ListPage(
	ctx context.Context,
	actorID uint,
	filter repositories.RentalFilter,
) (*repositories.PageResult[models.Rental], error) {
	user, err := requireUser(
		ctx, s.repos, actorID, false, false,
	)
	if err != nil {
		return nil, err
	}

	if err := validateRentalFilter(filter); err != nil {
		return nil, err
	}

	if user.Role == models.RoleUser {
		filter.UserID = user.ID
	}

	return s.repos.Rentals.ListPage(ctx, filter)
}

func (s *RentalService) List(
	ctx context.Context,
	actorID uint,
	filter repositories.RentalFilter,
) ([]models.Rental, error) {
	page, err := s.ListPage(ctx, actorID, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}
