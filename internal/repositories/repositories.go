package repositories

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

var (
	ErrNotFound   = errors.New("запись не найдена")
	ErrDuplicate  = errors.New("запись уже существует")
	ErrReferenced = errors.New("запись связана с другими данными")
	ErrConstraint = errors.New("нарушено ограничение данных")
)

// Repositories объединяет репозитории приложения.
type Repositories struct {
	Users    *UserRepository
	Cars     *CarRepository
	Rentals  *RentalRepository
	Tariffs  *TariffRepository
	Zones    *ZoneRepository
	Sessions *SessionRepository
	Stats    *StatsRepository
}

// New создаёт репозитории на основе соединения
// с базой данных или существующей транзакции.
func New(db *gorm.DB) *Repositories {
	return &Repositories{
		Users:    &UserRepository{db: db},
		Cars:     &CarRepository{db: db},
		Rentals:  &RentalRepository{db: db},
		Tariffs:  &TariffRepository{db: db},
		Zones:    &ZoneRepository{db: db},
		Sessions: &SessionRepository{db: db},
		Stats:    &StatsRepository{db: db},
	}
}

// normalizeError преобразует ошибки базы данных
// в понятные для сервисного слоя ошибки.
func normalizeError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}

	var pgErr interface {
		SQLState() string
	}

	if errors.As(err, &pgErr) {
		switch pgErr.SQLState() {
		case "23505":
			return ErrDuplicate
		case "23503":
			return ErrReferenced
		case "23502", "23514":
			return ErrConstraint
		}
	}

	return err
}

// checkAffected проверяет результат изменения
// или удаления записи.
func checkAffected(result *gorm.DB) error {
	if result.Error != nil {
		return normalizeError(result.Error)
	}

	if result.RowsAffected == 0 {
		return ErrNotFound
	}

	return nil
}

// searchPattern формирует шаблон поиска подстроки.
// Специальные символы LIKE экранируются.
func searchPattern(query string) string {
	query = strings.TrimSpace(query)

	replacer := strings.NewReplacer(
		"\\", "\\\\",
		"%", "\\%",
		"_", "\\_",
	)

	return "%" + replacer.Replace(query) + "%"
}

// applySort разрешает сортировку только по заранее
// определённым именам столбцов.
func applySort(
	db *gorm.DB,
	allowed map[string]string,
	field string,
	direction string,
	fallback string,
) *gorm.DB {
	column, ok := allowed[field]

	if !ok {
		column = fallback
	}

	order := "ASC"

	if strings.EqualFold(direction, "desc") {
		order = "DESC"
	}

	return db.Order(column + " " + order)
}
