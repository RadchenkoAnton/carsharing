package services

import (
	"context"
	"errors"

	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"gorm.io/gorm"
)

var (
	ErrInvalidCredentials = errors.New("неверная электронная почта или пароль")
	ErrUnauthorized       = errors.New("необходимо войти в систему")
	ErrForbidden          = errors.New("недостаточно прав для выполнения операции")
	ErrCarUnavailable     = errors.New("автомобиль недоступен для аренды")
	ErrActiveRental       = errors.New("у пользователя уже есть активная аренда")
	ErrRentalCompleted    = errors.New("аренда уже завершена")
	ErrInvalidState       = errors.New("операция невозможна в текущем состоянии")
)

// Services объединяет сервисы приложения.
type Services struct {
	Auth    *AuthService
	Cars    *CarService
	Tariffs *TariffService
	Zones   *ZoneService
	Users   *UserService
	Rentals *RentalService
	Stats   *StatsService
}

// New создаёт сервисный слой приложения.
func New(db *gorm.DB) *Services {
	repos := repositories.New(db)

	return &Services{
		Auth: &AuthService{
			db:    db,
			repos: repos,
		},
		Cars: &CarService{
			db:    db,
			repos: repos,
		},
		Tariffs: &TariffService{
			db:    db,
			repos: repos,
		},
		Zones: &ZoneService{
			db:    db,
			repos: repos,
		},
		Users: &UserService{
			db:    db,
			repos: repos,
		},
		Rentals: &RentalService{
			db:    db,
			repos: repos,
		},
		Stats: &StatsService{
			db: db,
		},
	}
}

// withTransaction выполняет операции с репозиториями
// в рамках одной транзакции базы данных.
func withTransaction(
	ctx context.Context,
	db *gorm.DB,
	fn func(*repositories.Repositories) error,
) error {
	return db.WithContext(ctx).
		Transaction(func(tx *gorm.DB) error {
			return fn(repositories.New(tx))
		})
}

// requireUser получает актуальные данные пользователя
// и проверяет необходимые права доступа.
// Блокировка допустима только внутри транзакции.
func requireUser(
	ctx context.Context,
	repos *repositories.Repositories,
	userID uint,
	adminRequired bool,
	lock bool,
) (*models.User, error) {
	if userID == 0 {
		return nil, ErrUnauthorized
	}

	var user *models.User
	var err error

	if lock {
		user, err = repos.Users.FindByIDForUpdate(
			ctx, userID,
		)
	} else {
		user, err = repos.Users.FindByID(
			ctx, userID,
		)
	}

	if errors.Is(err, repositories.ErrNotFound) {
		return nil, ErrUnauthorized
	}

	if err != nil {
		return nil, err
	}

	if user.Role != models.RoleUser &&
		user.Role != models.RoleAdmin {
		return nil, ErrForbidden
	}

	if adminRequired && user.Role != models.RoleAdmin {
		return nil, ErrForbidden
	}

	return user, nil
}

// withAdmin выполняет административную операцию
// после проверки и блокировки записи администратора.
func withAdmin(
	ctx context.Context,
	db *gorm.DB,
	actorID uint,
	fn func(*repositories.Repositories) error,
) error {
	return withTransaction(
		ctx,
		db,
		func(repos *repositories.Repositories) error {
			if _, err := requireUser(
				ctx, repos, actorID, true, true,
			); err != nil {
				return err
			}

			return fn(repos)
		},
	)
}

// validatePriceRange проверяет границы ценового фильтра.
func validatePriceRange(min, max *int64) error {
	validation := NewValidationError()

	if min != nil && *min < 0 {
		validation.Add(
			"min_price",
			"Минимальная стоимость не может быть отрицательной",
		)
	}

	if max != nil && *max < 0 {
		validation.Add(
			"max_price",
			"Максимальная стоимость не может быть отрицательной",
		)
	}

	if min != nil && max != nil && *min > *max {
		validation.Add(
			"max_price",
			"Максимальная стоимость должна быть не меньше минимальной",
		)
	}

	return validation.Result()
}
