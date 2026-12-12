package services

import (
	"errors"
	"testing"
	"time"

	"carsharing/internal/repositories"
)

func TestCalculateRentalCost(t *testing.T) {
	start := time.Date(
		2026, time.December, 9,
		12, 0, 0, 0,
		time.UTC,
	)

	tests := []struct {
		name        string
		duration    time.Duration
		price       int64
		wantMinutes int64
		wantCost    int64
		wantError   bool
	}{
		{
			"zero duration minimum charge",
			0, 1200, 1, 1200, false,
		},
		{
			"one second",
			time.Second, 1200, 1, 1200, false,
		},
		{
			"59 seconds",
			59 * time.Second, 1200, 1, 1200, false,
		},
		{
			"exact minute",
			time.Minute, 1200, 1, 1200, false,
		},
		{
			"minute and one second",
			61 * time.Second, 1200, 2, 2400, false,
		},
		{
			"exact two minutes",
			2 * time.Minute, 1200, 2, 2400, false,
		},
		{
			"partial third minute",
			125 * time.Second, 1200, 3, 3600, false,
		},
		{
			"one hour",
			time.Hour, 1200, 60, 72000, false,
		},
		{
			"fractional ruble price",
			3 * time.Minute, 1255, 3, 3765, false,
		},
		{
			"subsecond duration",
			time.Millisecond, 1200, 1, 1200, false,
		},
		{
			"negative duration",
			-time.Second, 1200, 0, 0, true,
		},
		{
			"zero price",
			time.Minute, 0, 0, 0, true,
		},
		{
			"negative price",
			time.Minute, -100, 0, 0, true,
		},
		{
			"multiplication overflow",
			2 * time.Minute, 1<<63 - 1, 0, 0, true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			minutes, cost, err := CalculateRentalCost(
				start,
				start.Add(tt.duration),
				tt.price,
			)

			if tt.wantError {
				if !errors.Is(err, ErrInvalidState) {
					t.Errorf(
						"expected ErrInvalidState, got %v",
						err,
					)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if minutes != tt.wantMinutes ||
				cost != tt.wantCost {
				t.Errorf(
					"got (%d, %d), want (%d, %d)",
					minutes,
					cost,
					tt.wantMinutes,
					tt.wantCost,
				)
			}
		})
	}
}

func TestCalculateRentalCostInvalidTime(t *testing.T) {
	now := time.Now()

	tests := []struct {
		name  string
		start time.Time
		end   time.Time
	}{
		{
			"zero start",
			time.Time{},
			now,
		},
		{
			"zero end",
			now,
			time.Time{},
		},
		{
			"duration overflow",
			time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC),
			time.Date(2300, 1, 1, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := CalculateRentalCost(
				tt.start,
				tt.end,
				1200,
			)

			if !errors.Is(err, ErrInvalidState) {
				t.Errorf(
					"expected ErrInvalidState, got %v",
					err,
				)
			}
		})
	}
}

func TestRentalFilter(t *testing.T) {
	from := time.Date(
		2026, time.December, 1,
		0, 0, 0, 0,
		time.UTC,
	)

	to := from.AddDate(0, 1, 0)

	tests := []struct {
		name   string
		filter repositories.RentalFilter
		valid  bool
	}{
		{
			"empty",
			repositories.RentalFilter{},
			true,
		},
		{
			"active",
			repositories.RentalFilter{
				Status: "active",
			},
			true,
		},
		{
			"completed",
			repositories.RentalFilter{
				Status: "completed",
			},
			true,
		},
		{
			"invalid status",
			repositories.RentalFilter{
				Status: "unknown",
			},
			false,
		},
		{
			"valid period",
			repositories.RentalFilter{
				DateFrom: &from,
				DateTo:   &to,
			},
			true,
		},
		{
			"reversed period",
			repositories.RentalFilter{
				DateFrom: &to,
				DateTo:   &from,
			},
			false,
		},
		{
			"equal dates",
			repositories.RentalFilter{
				DateFrom: &from,
				DateTo:   &from,
			},
			false,
		},
		{
			"from only",
			repositories.RentalFilter{
				DateFrom: &from,
			},
			true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validateRentalFilter(tt.filter) == nil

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
