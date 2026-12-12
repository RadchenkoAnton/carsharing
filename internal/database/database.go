package database

import (
	"fmt"

	"carsharing/internal/config"
	"carsharing/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Connect устанавливает соединение с PostgreSQL.
func Connect(cfg config.Config) (*gorm.DB, error) {
	db, err := gorm.Open(
		postgres.Open(cfg.DSN()),
		&gorm.Config{
			Logger: logger.Default.LogMode(logger.Silent),
		},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"ошибка подключения к PostgreSQL: %w", err,
		)
	}

	return db, nil
}

// Migrate обновляет структуру базы данных.
// Все изменения выполняются в одной транзакции.
func Migrate(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		hasCars := tx.Migrator().HasTable(&models.Car{})

		legacy := hasCars &&
			tx.Migrator().HasColumn(
				&models.Car{},
				"price_per_minute",
			)

		if err := tx.AutoMigrate(
			&models.User{},
			&models.Tariff{},
			&models.Zone{},
		); err != nil {
			return err
		}

		if !hasCars || legacy {
			if err := seedReferences(tx); err != nil {
				return err
			}
		}

		if legacy {
			if err := migrateLegacyCars(tx); err != nil {
				return err
			}
		}

		if err := tx.AutoMigrate(
			&models.Car{},
			&models.Rental{},
			&models.Session{},
		); err != nil {
			return err
		}

		if !hasCars {
			return seedCars(tx)
		}

		return nil
	})
}

// migrateLegacyCars переносит тарифы автомобилей
// из старого столбца в отдельную таблицу tariffs.
func migrateLegacyCars(tx *gorm.DB) error {
	if err := tx.Exec(`
		ALTER TABLE cars
		ADD COLUMN IF NOT EXISTS tariff_id bigint,
		ADD COLUMN IF NOT EXISTS zone_id bigint
	`).Error; err != nil {
		return err
	}

	type legacyCar struct {
		ID             uint
		PlateNumber    string
		PricePerMinute int64
	}

	var cars []legacyCar

	if err := tx.Table("cars").
		Select("id, plate_number, price_per_minute").
		Find(&cars).Error; err != nil {
		return err
	}

	for _, car := range cars {
		tariff, err := ensureTariff(
			tx,
			car.PricePerMinute,
		)
		if err != nil {
			return err
		}

		zoneName := "Центральный округ"

		for _, item := range demoCars {
			if item.Plate == car.PlateNumber {
				zoneName = item.Zone
				break
			}
		}

		var zone models.Zone

		if err := tx.Where("name = ?", zoneName).
			First(&zone).Error; err != nil {
			return err
		}

		if err := tx.Table("cars").
			Where("id = ?", car.ID).
			Updates(map[string]interface{}{
				"tariff_id": tariff.ID,
				"zone_id":   zone.ID,
			}).Error; err != nil {
			return err
		}
	}

	var invalid int64

	if err := tx.Table("cars AS c").
		Joins("LEFT JOIN tariffs AS t ON t.id = c.tariff_id").
		Joins("LEFT JOIN zones AS z ON z.id = c.zone_id").
		Where(`
			t.id IS NULL OR
			z.id IS NULL OR
			t.price_per_minute <> c.price_per_minute
		`).
		Count(&invalid).Error; err != nil {
		return err
	}

	if invalid != 0 {
		return fmt.Errorf(
			"не удалось перенести данные %d автомобилей",
			invalid,
		)
	}

	if err := tx.Exec(`
		ALTER TABLE cars
		ALTER COLUMN tariff_id SET NOT NULL,
		ALTER COLUMN zone_id SET NOT NULL
	`).Error; err != nil {
		return err
	}

	// Старый столбец удаляется только после проверки,
	// что все тарифы успешно перенесены без изменения цен.
	return tx.Exec(`
		ALTER TABLE cars DROP COLUMN price_per_minute
	`).Error
}
