package web

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"carsharing/internal/repositories"
	"carsharing/internal/services"
)

// publicStatistics содержит показатели,
// доступные обеим ролям приложения.
type publicStatistics struct {
	TotalUsers       int64
	TotalCars        int64
	AvailableCars    int64
	RentedCars       int64
	MaintenanceCars  int64
	TotalRentals     int64
	ActiveRentals    int64
	CompletedRentals int64
	AverageDuration  string
}

// financialStatistics передаётся в представление
// только для администратора.
type financialStatistics struct {
	AverageCost string
	Revenue     string
}

type statisticsPageData struct {
	catalogPageData

	Summary publicStatistics
	Finance *financialStatistics

	Monthly []repositories.MonthlyRental
	Popular []repositories.PopularCar
}

// formatRevenue преобразует целое десятичное
// число копеек в рубли без ограничения int64
// и без потери точности.
func formatRevenue(value string) (string, error) {
	if value == "" {
		return "", errors.New(
			"отсутствует значение выручки",
		)
	}

	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return "", errors.New(
				"некорректное значение выручки",
			)
		}
	}

	value = strings.TrimLeft(value, "0")

	if value == "" {
		value = "0"
	}

	for len(value) < 3 {
		value = "0" + value
	}

	index := len(value) - 2

	return value[:index] +
		"," +
		value[index:], nil
}

// formatAverageDuration отображает среднее
// фактическое время аренды в минутах.
func formatAverageDuration(
	value float64,
) (string, error) {
	if math.IsNaN(value) ||
		math.IsInf(value, 0) ||
		value < 0 {
		return "", errors.New(
			"некорректная средняя продолжительность",
		)
	}

	return strings.ReplaceAll(
		fmt.Sprintf("%.2f", value),
		".",
		",",
	), nil
}

// buildStatisticsPageData отделяет публичные
// показатели от финансовых данных администратора.
func buildStatisticsPageData(
	r *http.Request,
	stats *services.Statistics,
) (statisticsPageData, error) {
	data := statisticsPageData{
		catalogPageData: newCatalogData(r),
	}

	if stats == nil {
		return data, services.ErrInvalidState
	}

	summary := stats.Summary

	duration, err := formatAverageDuration(
		summary.AverageDurationMinutes,
	)
	if err != nil {
		return data, err
	}

	data.Summary = publicStatistics{
		TotalUsers:       summary.TotalUsers,
		TotalCars:        summary.TotalCars,
		AvailableCars:    summary.AvailableCars,
		RentedCars:       summary.RentedCars,
		MaintenanceCars:  summary.MaintenanceCars,
		TotalRentals:     summary.TotalRentals,
		ActiveRentals:    summary.ActiveRentals,
		CompletedRentals: summary.CompletedRentals,
		AverageDuration:  duration,
	}

	data.Monthly = stats.Monthly
	data.Popular = stats.Popular

	// Для передачи финансовой информации
	// необходимы обе проверки.
	if data.IsAdmin && stats.CanViewRevenue {
		revenue, err := formatRevenue(
			summary.Revenue,
		)
		if err != nil {
			return data, err
		}

		data.Finance = &financialStatistics{
			AverageCost: formatMoney(
				summary.AverageCost,
			),
			Revenue: revenue,
		}
	}

	return data, nil
}

// statisticsPage отображает рассчитанные
// сервисным слоем статистические показатели.
func (s *Server) statisticsPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.services == nil ||
		s.services.Stats == nil {
		internalError(w)
		return
	}

	identity, ok := identityFromRequest(r)

	if !ok {
		unauthorizedResponse(w, r)
		return
	}

	stats, err := s.services.Stats.Get(
		r.Context(),
		identity.UserID,
	)
	if err != nil {
		catalogError(
			w, r, err, "/",
		)
		return
	}

	data, err := buildStatisticsPageData(
		r,
		stats,
	)
	if err != nil {
		catalogError(
			w, r, err, "/",
		)
		return
	}

	renderAuthPage(
		w, r,
		"statistics",
		http.StatusOK,
		data,
	)
}

// authorDetails содержит сведения об авторе
// учебного проекта.
//
// Контакты и даты будут заполнены после
// получения подтверждённых сведений от автора.
type authorDetails struct {
	FullName    string
	Group       string
	University  string
	Course      string
	Direction   string
	Supervisor  string
	Topic       string
	Contact     string
	StartedAt   string
	CompletedAt string
}

type authorPageData struct {
	catalogPageData
	Author authorDetails
}

func projectAuthor() authorDetails {
	return authorDetails{
		FullName: "Радченко Антон Дмитриевич",
		Group:    "ТРПО24-1",
		University: "Финансовый университет " +
			"при Правительстве Российской Федерации",
		Course: "3",
		Direction: "09.03.04 — " +
			"Программная инженерия",
		Supervisor: "Эбрахим Али",
		Topic: "Информационно-справочная система " +
			"сервиса каршеринга",

		Contact:     "245182@edu.fa.ru",
		StartedAt:   "Октябрь 2026 г.",
		CompletedAt: "Декабрь 2026 г.",
	}
}

// authorPage отображает сведения об авторе
// на отдельной защищённой странице.
func (s *Server) authorPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	renderAuthPage(
		w, r,
		"about",
		http.StatusOK,
		authorPageData{
			catalogPageData: newCatalogData(r),
			Author:          projectAuthor(),
		},
	)
}
