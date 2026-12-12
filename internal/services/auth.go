package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const SessionLifetime = 24 * time.Hour

// Фиктивный хеш используется при попытке входа
// с неизвестной электронной почтой.
var dummyPasswordHash, dummyPasswordHashErr = bcrypt.GenerateFromPassword(
	[]byte("carsharing-dummy-not-a-real-password"),
	bcrypt.DefaultCost,
)

// AuthService реализует регистрацию, вход,
// создание и завершение пользовательских сессий.
type AuthService struct {
	db    *gorm.DB
	repos *repositories.Repositories
}

// RegistrationInput содержит данные регистрации.
type RegistrationInput struct {
	FullName string
	Email    string
	Password string
}

// LoginResult содержит данные успешного входа.
type LoginResult struct {
	User      models.User
	Token     string
	CSRFToken string
	ExpiresAt time.Time
}

// Register создаёт нового пользователя.
// Самостоятельная регистрация администратора запрещена.
func (s *AuthService) Register(
	ctx context.Context,
	input RegistrationInput,
) (*models.User, error) {
	input.FullName = strings.TrimSpace(input.FullName)
	input.Email = normalizeEmail(input.Email)

	validation := NewValidationError()

	validateFullName(validation, input.FullName)
	validateEmail(validation, input.Email)
	validatePassword(validation, input.Password)

	if err := validation.Result(); err != nil {
		return nil, err
	}

	hash, err := bcrypt.GenerateFromPassword(
		[]byte(input.Password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		return nil, err
	}

	user := models.User{
		FullName:     input.FullName,
		Email:        input.Email,
		PasswordHash: string(hash),
		Role:         models.RoleUser,
	}

	if err := s.repos.Users.Create(ctx, &user); err != nil {
		if errors.Is(err, repositories.ErrDuplicate) {
			validation.Add(
				"email",
				"Пользователь с такой почтой уже существует",
			)
			return nil, validation
		}

		return nil, err
	}

	user.PasswordHash = ""

	return &user, nil
}

// generateToken создаёт случайный токен длиной 64 символа.
func generateToken() (string, error) {
	data := make([]byte, 32)

	if _, err := rand.Read(data); err != nil {
		return "", err
	}

	return hex.EncodeToString(data), nil
}

// hashToken вычисляет SHA-256 токена сессии.
// Исходный токен не сохраняется в базе данных.
func hashToken(token string) string {
	hash := sha256.Sum256([]byte(token))

	return hex.EncodeToString(hash[:])
}

func validToken(token string) bool {
	if len(token) != 64 {
		return false
	}

	_, err := hex.DecodeString(token)

	return err == nil
}

// Login проверяет учётные данные и создаёт новую сессию.
func (s *AuthService) Login(
	ctx context.Context,
	email string,
	password string,
) (*LoginResult, error) {
	email = normalizeEmail(email)

	if email == "" ||
		len(email) > 255 ||
		password == "" ||
		len(password) > 72 {
		return nil, ErrInvalidCredentials
	}

	user, err := s.repos.Users.FindByEmail(ctx, email)

	if errors.Is(err, repositories.ErrNotFound) {
		if dummyPasswordHashErr != nil {
			return nil, dummyPasswordHashErr
		}

		_ = bcrypt.CompareHashAndPassword(
			dummyPasswordHash,
			[]byte(password),
		)

		return nil, ErrInvalidCredentials
	}

	if err != nil {
		return nil, err
	}

	// Дорогая проверка BCrypt выполняется до начала
	// транзакции и блокировки записи пользователя.
	if err := bcrypt.CompareHashAndPassword(
		[]byte(user.PasswordHash),
		[]byte(password),
	); err != nil {
		return nil, ErrInvalidCredentials
	}

	token, err := generateToken()
	if err != nil {
		return nil, err
	}

	csrfToken, err := generateToken()
	if err != nil {
		return nil, err
	}

	result := &LoginResult{}

	err = withTransaction(
		ctx,
		s.db,
		func(repos *repositories.Repositories) error {
			currentUser, err := repos.Users.
				FindByIDForUpdate(ctx, user.ID)

			if errors.Is(err, repositories.ErrNotFound) {
				return ErrInvalidCredentials
			}

			if err != nil {
				return err
			}

			// Если учётные данные изменились после
			// проверки BCrypt, вход необходимо отклонить.
			if currentUser.Email != email ||
				currentUser.PasswordHash != user.PasswordHash {
				return ErrInvalidCredentials
			}

			now := time.Now().UTC()
			expiresAt := now.Add(SessionLifetime)

			session := models.Session{
				UserID:    currentUser.ID,
				TokenHash: hashToken(token),
				CSRFToken: csrfToken,
				ExpiresAt: expiresAt,
			}

			if err := repos.Sessions.Create(
				ctx,
				&session,
			); err != nil {
				return err
			}

			currentUser.PasswordHash = ""

			*result = LoginResult{
				User:      *currentUser,
				Token:     token,
				CSRFToken: csrfToken,
				ExpiresAt: expiresAt,
			}

			return nil
		},
	)

	if err != nil {
		return nil, err
	}

	return result, nil
}

// Authenticate возвращает действующую сессию.
// Роль пользователя загружается из PostgreSQL.
func (s *AuthService) Authenticate(
	ctx context.Context,
	token string,
) (*models.Session, error) {
	if !validToken(token) {
		return nil, ErrUnauthorized
	}

	session, err := s.repos.Sessions.FindByTokenHash(
		ctx,
		hashToken(token),
		time.Now().UTC(),
	)

	if errors.Is(err, repositories.ErrNotFound) {
		return nil, ErrUnauthorized
	}

	if err != nil {
		return nil, err
	}

	return session, nil
}

// Logout удаляет текущую сессию пользователя.
func (s *AuthService) Logout(
	ctx context.Context,
	token string,
) error {
	if !validToken(token) {
		return nil
	}

	return s.repos.Sessions.DeleteByTokenHash(
		ctx,
		hashToken(token),
	)
}

// CleanupExpiredSessions удаляет просроченные сессии.
func (s *AuthService) CleanupExpiredSessions(
	ctx context.Context,
) error {
	return s.repos.Sessions.DeleteExpired(
		ctx,
		time.Now().UTC(),
	)
}

// EnsureAdmin создаёт первоначального администратора.
// Пароль передаётся из конфигурации окружения.
// Существующие аккаунты не повышаются в роли
// автоматически, а их пароли не перезаписываются.
func (s *AuthService) EnsureAdmin(
	ctx context.Context,
	fullName string,
	email string,
	password string,
) error {
	fullName = strings.TrimSpace(fullName)
	email = normalizeEmail(email)

	validation := NewValidationError()

	validateFullName(validation, fullName)
	validateEmail(validation, email)

	if err := validation.Result(); err != nil {
		return err
	}

	existing, err := s.repos.Users.FindByEmail(ctx, email)

	if err == nil {
		if existing.Role != models.RoleAdmin {
			return ErrForbidden
		}

		return nil
	}

	if !errors.Is(err, repositories.ErrNotFound) {
		return err
	}

	validatePassword(validation, password)

	if err := validation.Result(); err != nil {
		return err
	}

	hash, err := bcrypt.GenerateFromPassword(
		[]byte(password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		return err
	}

	admin := models.User{
		FullName:     fullName,
		Email:        email,
		PasswordHash: string(hash),
		Role:         models.RoleAdmin,
	}

	err = s.repos.Users.Create(ctx, &admin)

	if errors.Is(err, repositories.ErrDuplicate) {
		existing, findErr := s.repos.Users.FindByEmail(
			ctx,
			email,
		)

		if findErr != nil {
			return findErr
		}

		if existing.Role != models.RoleAdmin {
			return ErrForbidden
		}

		return nil
	}

	return err
}
