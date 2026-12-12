package repositories

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// StatsRepository выполняет агрегирующие запросы
// для получения статистических показателей.
type StatsRepository struct {
	db *gorm.DB
}

// StatsSummary содержит основные показатели сервиса.
// Денежные значения представлены в копейках.
type StatsSummary struct {
	TotalUsers             int64
	TotalCars              int64
	AvailableCars          int64
	RentedCars             int64
	MaintenanceCars        int64
	TotalRentals           int64
	ActiveRentals          int64
	CompletedRentals       int64
	AverageDurationMinutes float64
	AverageCost            int64
	Revenue                string
}

// MonthlyRental содержит количество начатых аренд
// за календарный месяц в формате YYYY-MM.
type MonthlyRental struct {
	Month       string
	RentalCount int64
}

// PopularCar представляет автомобиль и количество
// связанных с ним завершённых аренд.
type PopularCar struct {
	CarID       uint
	Brand       string
	Model       string
	PlateNumber string
	RentalCount int64
}

// Summary получает общие показатели системы.
func (r *StatsRepository) Summary(
	ctx context.Context,
) (StatsSummary, error) {
	var summary StatsSummary

	err := r.db.WithContext(ctx).Raw(`
		SELECT
			(SELECT COUNT(*) FROM users)
				AS total_users,
			(SELECT COUNT(*) FROM cars)
				AS total_cars,
			(SELECT COUNT(*) FROM cars
			 WHERE status = 'available')
				AS available_cars,
			(SELECT COUNT(*) FROM cars
			 WHERE status = 'rented')
				AS rented_cars,
			(SELECT COUNT(*) FROM cars
			 WHERE status = 'maintenance')
				AS maintenance_cars,
			COUNT(*) AS total_rentals,
			COUNT(*) FILTER (
				WHERE ended_at IS NULL
			) AS active_rentals,
			COUNT(*) FILTER (
				WHERE ended_at IS NOT NULL
			) AS completed_rentals,
			COALESCE(
				AVG(
					EXTRACT(
						EPOCH FROM (ended_at - started_at)
					) / 60
				) FILTER (
					WHERE ended_at IS NOT NULL
				),
				0
			)::double precision
				AS average_duration_minutes,
			COALESCE(
				ROUND(
					AVG(total_cost) FILTER (
						WHERE ended_at IS NOT NULL
					)
				),
				0
			)::bigint AS average_cost,
			COALESCE(
				SUM(total_cost) FILTER (
					WHERE ended_at IS NOT NULL
				),
				0
			)::text AS revenue
		FROM rentals
	`).Scan(&summary).Error

	return summary, normalizeError(err)
}

// Monthly возвращает количество аренд,
// начатых в пределах заданного периода.
// Для группировки используется часовой пояс UTC.
func (r *StatsRepository) Monthly(
	ctx context.Context,
	from time.Time,
	to time.Time,
) ([]MonthlyRental, error) {
	rows := make([]MonthlyRental, 0)

	err := r.db.WithContext(ctx).Raw(`
		SELECT
			TO_CHAR(
				started_at AT TIME ZONE 'UTC',
				'YYYY-MM'
			) AS month,
			COUNT(*) AS rental_count
		FROM rentals
		WHERE started_at >= ?
		  AND started_at < ?
		GROUP BY 1
		ORDER BY 1
	`,
		from,
		to,
	).Scan(&rows).Error

	return rows, normalizeError(err)
}

// Popular возвращает пять автомобилей
// с наибольшим количеством завершённых аренд.
func (r *StatsRepository) Popular(
	ctx context.Context,
) ([]PopularCar, error) {
	rows := make([]PopularCar, 0)

	err := r.db.WithContext(ctx).Raw(`
		SELECT
			c.id AS car_id,
			c.brand,
			c.model,
			c.plate_number,
			COUNT(*) AS rental_count
		FROM rentals r
		JOIN cars c ON c.id = r.car_id
		WHERE r.ended_at IS NOT NULL
		GROUP BY
			c.id,
			c.brand,
			c.model,
			c.plate_number
		ORDER BY rental_count DESC, c.id ASC
		LIMIT 5
	`).Scan(&rows).Error

	return rows, normalizeError(err)
}
