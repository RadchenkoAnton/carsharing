package services

import (
	"context"
	"errors"
	"strings"

	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// UserService реализует управление профилем
// и административное управление ролями.
type UserService struct {
	db    *gorm.DB
	repos *repositories.Repositories
}

// ProfileInput содержит изменяемые данные профиля.
type ProfileInput struct {
	FullName string
	Email    string
}

// PasswordInput содержит данные для изменения пароля.
type PasswordInput struct {
	CurrentPassword string
	NewPassword     string
}

// Profile возвращает сведения о текущем пользователе.
func (s *UserService) Profile(
	ctx context.Context,
	actorID uint,
) (*models.User, error) {
	user, err := requireUser(
		ctx, s.repos, actorID, false, false,
	)

	if err != nil {
		return nil, err
	}

	user.PasswordHash = ""

	return user, nil
}

// UpdateProfile изменяет только собственный профиль.
func (s *UserService) UpdateProfile(
	ctx context.Context,
	actorID uint,
	input ProfileInput,
) error {
	return withTransaction(
		ctx,
		s.db,
		func(repos *repositories.Repositories) error {
			user, err := requireUser(
				ctx, repos, actorID, false, true,
			)
			if err != nil {
				return err
			}

			input.FullName = strings.TrimSpace(
				input.FullName,
			)
			input.Email = normalizeEmail(input.Email)

			validation := NewValidationError()

			validateFullName(
				validation,
				input.FullName,
			)

			validateEmail(
				validation,
				input.Email,
			)

			if err := validation.Result(); err != nil {
				return err
			}

			err = repos.Users.UpdateProfile(
				ctx,
				user.ID,
				input.FullName,
				input.Email,
			)

			if errors.Is(
				err, repositories.ErrDuplicate,
			) {
				validation.Add(
					"email",
					"Эта электронная почта уже используется",
				)

				return validation
			}

			return err
		},
	)
}

// ChangePassword изменяет пароль текущего пользователя
// после проверки прежнего пароля.
// Все действующие сессии аннулируются.
func (s *UserService) ChangePassword(
	ctx context.Context,
	actorID uint,
	input PasswordInput,
) error {
	user, err := requireUser(
		ctx, s.repos, actorID, false, false,
	)
	if err != nil {
		return err
	}

	validation := NewValidationError()

	validatePassword(
		validation,
		input.NewPassword,
	)

	if input.CurrentPassword == "" ||
		len(input.CurrentPassword) > 72 {
		validation.Add(
			"current_password",
			"Введите текущий пароль",
		)
	}

	if input.CurrentPassword == input.NewPassword {
		validation.Add(
			"password",
			"Новый пароль должен отличаться от текущего",
		)
	}

	if err := validation.Result(); err != nil {
		return err
	}

	if err := bcrypt.CompareHashAndPassword(
		[]byte(user.PasswordHash),
		[]byte(input.CurrentPassword),
	); err != nil {
		validation.Add(
			"current_password",
			"Текущий пароль указан неверно",
		)

		return validation
	}

	hash, err := bcrypt.GenerateFromPassword(
		[]byte(input.NewPassword),
		bcrypt.DefaultCost,
	)
	if err != nil {
		return err
	}

	return withTransaction(
		ctx,
		s.db,
		func(repos *repositories.Repositories) error {
			current, err := requireUser(
				ctx, repos, actorID, false, true,
			)
			if err != nil {
				return err
			}

			if current.PasswordHash != user.PasswordHash {
				return ErrInvalidState
			}

			if err := repos.Users.UpdatePassword(
				ctx,
				current.ID,
				string(hash),
			); err != nil {
				return err
			}

			return repos.Sessions.DeleteByUser(
				ctx,
				current.ID,
			)
		},
	)
}

// List возвращает список пользователей.
// Доступ разрешён только администратору.
func (s *UserService) ListPage(
	ctx context.Context,
	actorID uint,
	filter repositories.UserFilter,
) (*repositories.PageResult[models.User], error) {
	if _, err := requireUser(
		ctx, s.repos, actorID, true, false,
	); err != nil {
		return nil, err
	}

	switch filter.Role {
	case "", models.RoleUser, models.RoleAdmin:
	default:
		validation := NewValidationError()

		validation.Add(
			"role",
			"Указана недопустимая роль",
		)

		return nil, validation
	}

	return s.repos.Users.ListPage(ctx, filter)
}

func (s *UserService) List(
	ctx context.Context,
	actorID uint,
	filter repositories.UserFilter,
) ([]models.User, error) {
	page, err := s.ListPage(ctx, actorID, filter)

	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

// ChangeRole изменяет роль другого пользователя.
// Администратор не может изменить собственную роль.
// Записи блокируются в порядке возрастания ID.
func (s *UserService) ChangeRole(
	ctx context.Context,
	actorID uint,
	targetID uint,
	role string,
) error {
	if _, err := requireUser(
		ctx, s.repos, actorID, true, false,
	); err != nil {
		return err
	}

	if actorID == targetID {
		return ErrForbidden
	}

	if role != models.RoleUser &&
		role != models.RoleAdmin {
		validation := NewValidationError()

		validation.Add(
			"role",
			"Выберите допустимую роль пользователя",
		)

		return validation
	}

	return withTransaction(
		ctx,
		s.db,
		func(repos *repositories.Repositories) error {
			var target *models.User
			var err error

			// Единый порядок блокировок снижает риск
			// взаимной блокировки двух администраторов.
			if actorID < targetID {
				if _, err := requireUser(
					ctx, repos, actorID, true, true,
				); err != nil {
					return err
				}

				target, err = repos.Users.
					FindByIDForUpdate(ctx, targetID)
			} else {
				target, err = repos.Users.
					FindByIDForUpdate(ctx, targetID)

				if err != nil {
					return err
				}

				if _, err := requireUser(
					ctx, repos, actorID, true, true,
				); err != nil {
					return err
				}
			}

			if err != nil {
				return err
			}

			if target.Role == role {
				return nil
			}

			// Смена роли при активной аренде запрещена.
			if _, err := repos.Rentals.FindActiveByUser(
				ctx, targetID,
			); err == nil {
				return ErrActiveRental
			} else if !errors.Is(
				err, repositories.ErrNotFound,
			) {
				return err
			}

			if err := repos.Users.UpdateRole(
				ctx,
				targetID,
				role,
			); err != nil {
				return err
			}

			// После изменения роли необходимо войти заново.
			return repos.Sessions.DeleteByUser(
				ctx,
				targetID,
			)
		},
	)
}
