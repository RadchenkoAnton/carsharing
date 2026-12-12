package database

import (
	"fmt"

	"carsharing/internal/models"

	"gorm.io/gorm"
)

type demoCar struct {
	Brand  string
	Model  string
	Plate  string
	Year   int
	Price  int64
	Zone   string
	Status string
}

var demoCars = []demoCar{
	{"Kia", "Rio", "А123ВС777", 2022, 1200, "Центральный округ", models.CarAvailable},
	{"Hyundai", "Solaris", "В456ЕК777", 2023, 1300, "Северный округ", models.CarAvailable},
	{"Volkswagen", "Polo", "М789ОР777", 2021, 1100, "Южный округ", models.CarAvailable},
	{"Skoda", "Rapid", "К321НТ777", 2022, 1400, "Центральный округ", models.CarAvailable},
	{"Haval", "Jolion", "Е654КМ777", 2024, 1800, "Северный округ", models.CarMaintenance},
	{"Geely", "Coolray", "Т987АВ777", 2024, 1700, "Южный округ", models.CarAvailable},
	{"Chery", "Tiggo 4", "О147РС777", 2023, 1600, "Центральный округ", models.CarAvailable},
	{"Renault", "Logan", "Н258УХ777", 2020, 1000, "Северный округ", models.CarAvailable},
}

// seedReferences создаёт демонстрационные тарифы и зоны.
func seedReferences(db *gorm.DB) error {
	zones := []models.Zone{
		{
			Name:        "Центральный округ",
			Description: "Центральная часть Москвы",
		},
		{
			Name:        "Северный округ",
			Description: "Северная часть Москвы",
		},
		{
			Name:        "Южный округ",
			Description: "Южная часть Москвы",
		},
	}

	for _, zone := range zones {
		var existing models.Zone

		if err := db.Where("name = ?", zone.Name).
			Attrs(zone).
			FirstOrCreate(&existing).Error; err != nil {
			return err
		}
	}

	for _, car := range demoCars {
		if _, err := ensureTariff(db, car.Price); err != nil {
			return err
		}
	}

	return nil
}

// tariffName формирует название демонстрационного тарифа.
func tariffName(price int64) string {
	category := "Эконом"

	if price >= 1600 {
		category = "Бизнес"
	} else if price >= 1300 {
		category = "Комфорт"
	}

	return fmt.Sprintf(
		"%s %d.%02d",
		category,
		price/100,
		price%100,
	)
}

// ensureTariff возвращает тариф с заданной стоимостью.
// Используется при первоначальном заполнении и миграции.
func ensureTariff(db *gorm.DB, price int64) (models.Tariff, error) {
	tariff := models.Tariff{}
	name := tariffName(price)

	err := db.Where("name = ?", name).
		Attrs(models.Tariff{
			Name:           name,
			Description:    "Поминутный тариф аренды автомобиля",
			PricePerMinute: price,
		}).
		FirstOrCreate(&tariff).Error

	if err != nil {
		return tariff, err
	}

	if tariff.PricePerMinute != price {
		return tariff, fmt.Errorf(
			"стоимость существующего тарифа %s не совпадает",
			name,
		)
	}

	return tariff, nil
}

// seedCars заполняет автопарк при первом создании базы.
func seedCars(db *gorm.DB) error {
	for _, item := range demoCars {
		tariff, err := ensureTariff(db, item.Price)
		if err != nil {
			return err
		}

		var zone models.Zone

		if err := db.Where("name = ?", item.Zone).
			First(&zone).Error; err != nil {
			return err
		}

		car := models.Car{
			Brand:       item.Brand,
			Model:       item.Model,
			PlateNumber: item.Plate,
			Year:        item.Year,
			TariffID:    tariff.ID,
			ZoneID:      zone.ID,
			Status:      item.Status,
		}

		if err := db.Create(&car).Error; err != nil {
			return err
		}
	}

	return nil
}
