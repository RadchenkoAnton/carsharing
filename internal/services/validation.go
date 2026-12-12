package services

import (
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"carsharing/internal/models"
)

const MaxPricePerMinute int64 = 1000000

// ValidationError содержит ошибки отдельных полей формы.
type ValidationError struct {
	Fields map[string]string
}

func NewValidationError() *ValidationError {
	return &ValidationError{
		Fields: make(map[string]string),
	}
}

func (e *ValidationError) Error() string {
	return "проверьте правильность заполнения полей"
}

func (e *ValidationError) Add(field, message string) {
	e.Fields[field] = message
}

func (e *ValidationError) HasErrors() bool {
	return len(e.Fields) > 0
}

func (e *ValidationError) Result() error {
	if e.HasErrors() {
		return e
	}

	return nil
}

func normalizeEmail(email string) string {
	if !utf8.ValidString(email) {
		return email
	}

	return strings.ToLower(strings.TrimSpace(email))
}

func validateText(
	validation *ValidationError,
	field string,
	label string,
	value string,
	minLength int,
	maxLength int,
) {
	if !utf8.ValidString(value) {
		validation.Add(
			field,
			label+": некорректная кодировка текста",
		)
		return
	}

	length := utf8.RuneCountInString(value)

	if length < minLength || length > maxLength {
		validation.Add(
			field,
			fmt.Sprintf(
				"%s: допустимая длина от %d до %d символов",
				label,
				minLength,
				maxLength,
			),
		)
		return
	}

	for _, char := range value {
		if unicode.IsControl(char) {
			validation.Add(
				field,
				label+": содержит недопустимые символы",
			)
			return
		}
	}
}

func validateFullName(
	validation *ValidationError,
	name string,
) {
	validateText(
		validation,
		"full_name",
		"ФИО",
		name,
		2,
		150,
	)
}

func validateEmail(
	validation *ValidationError,
	email string,
) {
	if !utf8.ValidString(email) {
		validation.Add(
			"email",
			"Введите корректную электронную почту",
		)
		return
	}

	address, err := mail.ParseAddress(email)

	if err != nil ||
		address.Address != email ||
		len(email) > 255 {
		validation.Add(
			"email",
			"Введите корректную электронную почту",
		)
	}
}

func validatePassword(
	validation *ValidationError,
	password string,
) {
	if !utf8.ValidString(password) {
		validation.Add(
			"password",
			"Пароль содержит некорректную кодировку",
		)
		return
	}

	if utf8.RuneCountInString(password) < 8 {
		validation.Add(
			"password",
			"Пароль должен содержать не менее 8 символов",
		)
		return
	}

	if len(password) > 72 {
		validation.Add(
			"password",
			"Пароль не должен превышать 72 байта",
		)
	}
}

// validateCar проверяет данные автомобиля.
func validateCar(car *models.Car) error {
	validation := NewValidationError()

	car.Brand = strings.TrimSpace(car.Brand)
	car.Model = strings.TrimSpace(car.Model)
	if utf8.ValidString(car.PlateNumber) {
		car.PlateNumber = strings.ToUpper(
			strings.TrimSpace(car.PlateNumber),
		)
	}

	validateText(
		validation,
		"brand",
		"Марка",
		car.Brand,
		1,
		100,
	)

	validateText(
		validation,
		"model",
		"Модель",
		car.Model,
		1,
		100,
	)

	validateText(
		validation,
		"plate_number",
		"Государственный номер",
		car.PlateNumber,
		1,
		20,
	)

	if car.Year < 1900 || car.Year > time.Now().Year() {
		validation.Add(
			"year",
			"Укажите корректный год выпуска",
		)
	}

	if car.TariffID == 0 {
		validation.Add(
			"tariff_id",
			"Выберите тариф",
		)
	}

	if car.ZoneID == 0 {
		validation.Add(
			"zone_id",
			"Выберите зону размещения",
		)
	}

	switch car.Status {
	case models.CarAvailable,
		models.CarRented,
		models.CarMaintenance:
	default:
		validation.Add(
			"status",
			"Выберите допустимый статус",
		)
	}

	return validation.Result()
}

// validateTariff проверяет данные тарифного плана.
func validateTariff(tariff *models.Tariff) error {
	validation := NewValidationError()

	tariff.Name = strings.TrimSpace(tariff.Name)
	tariff.Description = strings.TrimSpace(tariff.Description)

	validateText(
		validation,
		"name",
		"Название тарифа",
		tariff.Name,
		1,
		100,
	)

	validateText(
		validation,
		"description",
		"Описание",
		tariff.Description,
		0,
		500,
	)

	if tariff.PricePerMinute <= 0 ||
		tariff.PricePerMinute > MaxPricePerMinute {
		validation.Add(
			"price_per_minute",
			"Стоимость минуты должна быть больше 0 и не превышать 10000 рублей",
		)
	}

	return validation.Result()
}

// validateZone проверяет данные зоны каршеринга.
func validateZone(zone *models.Zone) error {
	validation := NewValidationError()

	zone.Name = strings.TrimSpace(zone.Name)
	zone.Description = strings.TrimSpace(zone.Description)

	validateText(
		validation,
		"name",
		"Название зоны",
		zone.Name,
		1,
		100,
	)

	validateText(
		validation,
		"description",
		"Описание",
		zone.Description,
		0,
		500,
	)

	return validation.Result()
}
