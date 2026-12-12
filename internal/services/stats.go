package services

import (
	"context"
	"database/sql"
	"time"

	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"gorm.io/gorm"
)

const StatisticsMonths = 12

// StatsService формирует статистические данные
// для отображения в пользовательском интерфейсе.
type StatsService struct {
	db *gorm.DB
}

// Statistics содержит показатели, диаграмму
// активности и наиболее популярные автомобили.
type Statistics struct {
	Summary        repositories.StatsSummary
	Monthly        []repositories.MonthlyRental
	Popular        []repositories.PopularCar
	CanViewRevenue bool
}

// monthWindow определяет период из 12 календарных
// месяцев, включая текущий месяц.
// Начало включается, конец не включается.
func monthWindow(now time.Time) (
	time.Time,
	time.Time,
) {
	now = now.UTC()

	current := time.Date(
		now.Year(),
		now.Month(),
		1,
		0, 0, 0, 0,
		time.UTC,
	)

	start := current.AddDate(
		0,
		-(StatisticsMonths - 1),
		0,
	)

	end := current.AddDate(0, 1, 0)

	return start, end
}

// fillMonths добавляет месяцы без аренд,
// чтобы диаграмма всегда содержала 12 значений.
func fillMonths(
	start time.Time,
	rows []repositories.MonthlyRental,
) []repositories.MonthlyRental {
	counts := make(map[string]int64)

	for _, row := range rows {
		counts[row.Month] = row.RentalCount
	}

	result := make(
		[]repositories.MonthlyRental,
		0,
		StatisticsMonths,
	)

	for i := 0; i < StatisticsMonths; i++ {
		month := start.AddDate(0, i, 0).
			Format("2006-01")

		result = append(
			result,
			repositories.MonthlyRental{
				Month:       month,
				RentalCount: counts[month],
			},
		)
	}

	return result
}

// Get возвращает статистику авторизованному
// пользователю. Выручка доступна администратору.
// Запросы выполняются в едином снимке данных.
func (s *StatsService) Get(
	ctx context.Context,
	actorID uint,
) (*Statistics, error) {
	var result Statistics

	start, end := monthWindow(time.Now())

	err := s.db.WithContext(ctx).Transaction(
		func(tx *gorm.DB) error {
			repos := repositories.New(tx)

			user, err := requireUser(
				ctx,
				repos,
				actorID,
				false,
				false,
			)
			if err != nil {
				return err
			}

			summary, err := repos.Stats.Summary(ctx)
			if err != nil {
				return err
			}

			monthly, err := repos.Stats.Monthly(
				ctx, start, end,
			)
			if err != nil {
				return err
			}

			popular, err := repos.Stats.Popular(ctx)
			if err != nil {
				return err
			}

			canViewRevenue := user.Role == models.RoleAdmin

			if !canViewRevenue {
				summary.Revenue = "0"
				summary.AverageCost = 0
			}

			result = Statistics{
				Summary:        summary,
				Monthly:        fillMonths(start, monthly),
				Popular:        popular,
				CanViewRevenue: canViewRevenue,
			}

			return nil
		},
		&sql.TxOptions{
			Isolation: sql.LevelRepeatableRead,
			ReadOnly:  true,
		},
	)

	if err != nil {
		return nil, err
	}

	return &result, nil
}
