package services

import (
	"testing"
	"time"

	"carsharing/internal/repositories"
)

func TestMonthWindow(t *testing.T) {
	tests := []struct {
		name      string
		now       time.Time
		wantStart string
		wantEnd   string
	}{
		{
			"December",
			time.Date(
				2026, 12, 9,
				12, 0, 0, 0,
				time.UTC,
			),
			"2026-01-01",
			"2027-01-01",
		},
		{
			"January",
			time.Date(
				2026, 1, 15,
				12, 0, 0, 0,
				time.UTC,
			),
			"2025-02-01",
			"2026-02-01",
		},
		{
			"leap year",
			time.Date(
				2024, 2, 29,
				12, 0, 0, 0,
				time.UTC,
			),
			"2023-03-01",
			"2024-03-01",
		},
		{
			"UTC month boundary",
			time.Date(
				2026, 1, 1,
				1, 0, 0, 0,
				time.FixedZone("UTC+3", 3*3600),
			),
			"2025-01-01",
			"2026-01-01",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end := monthWindow(tt.now)

			if start.Format("2006-01-02") != tt.wantStart {
				t.Errorf(
					"start = %v, want %s",
					start,
					tt.wantStart,
				)
			}

			if end.Format("2006-01-02") != tt.wantEnd {
				t.Errorf(
					"end = %v, want %s",
					end,
					tt.wantEnd,
				)
			}

			if start.Location() != time.UTC ||
				end.Location() != time.UTC {
				t.Error("month window must use UTC")
			}

			if !start.AddDate(
				0, StatisticsMonths, 0,
			).Equal(end) {
				t.Error("incorrect number of months")
			}
		})
	}
}

func TestFillMonths(t *testing.T) {
	start := time.Date(
		2026, 1, 1,
		0, 0, 0, 0,
		time.UTC,
	)

	rows := []repositories.MonthlyRental{
		{
			Month:       "2026-01",
			RentalCount: 5,
		},
		{
			Month:       "2026-04",
			RentalCount: 8,
		},
		{
			Month:       "2026-12",
			RentalCount: 12,
		},
		{
			Month:       "2025-12",
			RentalCount: 100,
		},
	}

	result := fillMonths(start, rows)

	if len(result) != StatisticsMonths {
		t.Fatalf(
			"got %d months, want %d",
			len(result),
			StatisticsMonths,
		)
	}

	for i, row := range result {
		wantMonth := start.AddDate(0, i, 0).
			Format("2006-01")

		if row.Month != wantMonth {
			t.Errorf(
				"month %d = %s, want %s",
				i,
				row.Month,
				wantMonth,
			)
		}
	}

	if result[0].RentalCount != 5 ||
		result[3].RentalCount != 8 ||
		result[11].RentalCount != 12 {
		t.Error("existing monthly values were not preserved")
	}

	if result[1].RentalCount != 0 {
		t.Error("missing month must contain zero")
	}

	var total int64

	for _, row := range result {
		total += row.RentalCount
	}

	if total != 25 {
		t.Errorf("total = %d, want 25", total)
	}
}

func TestFillMonthsEmpty(t *testing.T) {
	start := time.Date(
		2026, 1, 1,
		0, 0, 0, 0,
		time.UTC,
	)

	result := fillMonths(start, nil)

	if len(result) != StatisticsMonths {
		t.Fatalf(
			"got %d months, want %d",
			len(result),
			StatisticsMonths,
		)
	}

	for _, row := range result {
		if row.RentalCount != 0 {
			t.Errorf(
				"month %s has nonzero count",
				row.Month,
			)
		}
	}
}
