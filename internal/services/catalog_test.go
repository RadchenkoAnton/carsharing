package services

import (
	"strings"
	"testing"
	"time"

	"carsharing/internal/models"
)

func TestValidateCar(t *testing.T) {
	validCar := models.Car{
		Brand:       "Kia",
		Model:       "Rio",
		PlateNumber: "А123ВС777",
		Year:        2022,
		TariffID:    1,
		ZoneID:      1,
		Status:      models.CarAvailable,
	}

	tests := []struct {
		name   string
		change func(*models.Car)
		valid  bool
	}{
		{
			"valid",
			func(c *models.Car) {},
			true,
		},
		{
			"empty brand",
			func(c *models.Car) {
				c.Brand = " "
			},
			false,
		},
		{
			"empty model",
			func(c *models.Car) {
				c.Model = ""
			},
			false,
		},
		{
			"long plate",
			func(c *models.Car) {
				c.PlateNumber = strings.Repeat("А", 21)
			},
			false,
		},
		{
			"invalid plate encoding",
			func(c *models.Car) {
				c.PlateNumber = "A123\xff"
			},
			false,
		},
		{
			"old year",
			func(c *models.Car) {
				c.Year = 1899
			},
			false,
		},
		{
			"future year",
			func(c *models.Car) {
				c.Year = time.Now().Year() + 1
			},
			false,
		},
		{
			"missing tariff",
			func(c *models.Car) {
				c.TariffID = 0
			},
			false,
		},
		{
			"missing zone",
			func(c *models.Car) {
				c.ZoneID = 0
			},
			false,
		},
		{
			"invalid status",
			func(c *models.Car) {
				c.Status = "unknown"
			},
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			car := validCar
			tt.change(&car)

			got := validateCar(&car) == nil

			if got != tt.valid {
				t.Errorf(
					"valid = %v, want %v",
					got,
					tt.valid,
				)
			}
		})
	}
}

func TestCarNormalization(t *testing.T) {
	car := models.Car{
		Brand:       " Kia ",
		Model:       " Rio ",
		PlateNumber: " а123вс777 ",
		Year:        2022,
		TariffID:    1,
		ZoneID:      1,
		Status:      models.CarAvailable,
	}

	if err := validateCar(&car); err != nil {
		t.Fatal(err)
	}

	if car.Brand != "Kia" ||
		car.Model != "Rio" ||
		car.PlateNumber != "А123ВС777" {
		t.Error("car fields were not normalized")
	}
}

func TestManualCarStatus(t *testing.T) {
	tests := []struct {
		status string
		valid  bool
	}{
		{models.CarAvailable, true},
		{models.CarMaintenance, true},
		{models.CarRented, false},
		{"unknown", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			got := validateManualCarStatus(
				tt.status,
			) == nil

			if got != tt.valid {
				t.Errorf(
					"valid = %v, want %v",
					got,
					tt.valid,
				)
			}
		})
	}
}

func TestValidateTariff(t *testing.T) {
	tests := []struct {
		name  string
		price int64
		valid bool
	}{
		{"Эконом", 1200, true},
		{"", 1200, false},
		{"Эконом", 0, false},
		{"Эконом", -100, false},
		{"Эконом", 1, true},
		{"Эконом", MaxPricePerMinute, true},
		{"Эконом", MaxPricePerMinute + 1, false},
	}

	for _, tt := range tests {
		tariff := models.Tariff{
			Name:           tt.name,
			PricePerMinute: tt.price,
		}

		got := validateTariff(&tariff) == nil

		if got != tt.valid {
			t.Errorf(
				"name = %q, price = %d: valid = %v, want %v",
				tt.name,
				tt.price,
				got,
				tt.valid,
			)
		}
	}
}

func TestValidateZone(t *testing.T) {
	tests := []struct {
		name        string
		description string
		valid       bool
	}{
		{"Центральный округ", "", true},
		{"", "", false},
		{" ", "", false},
		{strings.Repeat("А", 101), "", false},
		{"Зона", strings.Repeat("А", 501), false},
		{"Зона", strings.Repeat("А", 500), true},
	}

	for _, tt := range tests {
		zone := models.Zone{
			Name:        tt.name,
			Description: tt.description,
		}

		got := validateZone(&zone) == nil

		if got != tt.valid {
			t.Errorf(
				"zone name = %q: valid = %v, want %v",
				tt.name,
				got,
				tt.valid,
			)
		}
	}
}

func TestValidatePriceRange(t *testing.T) {
	ptr := func(value int64) *int64 {
		return &value
	}

	tests := []struct {
		name  string
		min   *int64
		max   *int64
		valid bool
	}{
		{"empty", nil, nil, true},
		{"minimum only", ptr(1000), nil, true},
		{"maximum only", nil, ptr(2000), true},
		{"valid range", ptr(1000), ptr(2000), true},
		{"equal values", ptr(1000), ptr(1000), true},
		{"negative min", ptr(-1), nil, false},
		{"negative max", nil, ptr(-1), false},
		{"reversed range", ptr(2000), ptr(1000), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validatePriceRange(
				tt.min,
				tt.max,
			) == nil

			if got != tt.valid {
				t.Errorf(
					"valid = %v, want %v",
					got,
					tt.valid,
				)
			}
		})
	}
}
