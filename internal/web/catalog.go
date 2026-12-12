package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"carsharing/internal/models"
	"carsharing/internal/repositories"
	"carsharing/internal/services"
)

var errInvalidQuery = errors.New(
	"некорректные параметры запроса",
)

type sortOption struct {
	Key   string
	Label string
}

var carSortOptions = []sortOption{
	{"id", "Номер записи"},
	{"brand", "Марка"},
	{"model", "Модель"},
	{"year", "Год выпуска"},
	{"price", "Стоимость аренды"},
	{"status", "Статус"},
	{"zone", "Зона"},
	{"tariff", "Тариф"},
}

var rentalSortOptions = []sortOption{
	{"id", "Номер аренды"},
	{"started_at", "Начало аренды"},
	{"ended_at", "Завершение аренды"},
	{"cost", "Итоговая стоимость"},
	{"price", "Стоимость минуты"},
	{"car", "Автомобиль"},
	{"user", "Пользователь"},
}

// catalogPageData содержит только данные,
// необходимые предметным HTML-страницам.
type catalogPageData struct {
	FilterTariffs []models.Tariff
	FilterZones   []models.Zone

	ServerTimeMillis int64
	Identity         requestIdentity
	CSRFToken        string
	IsAdmin          bool

	Cars    []models.Car
	Car     *models.Car
	Rentals []models.Rental
	Rental  *models.Rental
	Active  *models.Rental

	Filter      url.Values
	SortOptions []sortOption
	Page        repositories.PageInfo
	PreviousURL string
	NextURL     string

	ErrorMessage string
	BackURL      string
}

func newCatalogData(
	r *http.Request,
) catalogPageData {
	identity, _ := identityFromRequest(r)

	return catalogPageData{
		ServerTimeMillis: time.Now().UnixMilli(),
		Identity:         identity,
		CSRFToken:        identity.CSRFToken,
		IsAdmin:          identity.Role == models.RoleAdmin,
	}
}

// formatMoney преобразует копейки в рубли
// без вычислений с плавающей точкой.
func formatMoney(value int64) string {
	if value < 0 {
		return "—"
	}

	return fmt.Sprintf(
		"%d,%02d",
		value/100,
		value%100,
	)
}

// Временные значения отображаются в UTC,
// как и календарные границы фильтров.
func formatTime(value time.Time) string {
	if value.IsZero() {
		return "—"
	}

	return value.UTC().
		Format("02.01.2006 15:04:05")
}

func formatEnd(value *time.Time) string {
	if value == nil {
		return "—"
	}

	return formatTime(*value)
}

func carStatusLabel(status string) string {
	switch status {
	case models.CarAvailable:
		return "Свободен"

	case models.CarRented:
		return "В аренде"

	case models.CarMaintenance:
		return "На обслуживании"

	default:
		return "Неизвестный статус"
	}
}

// parseMoneyFilter принимает рубли с точностью
// до двух десятичных знаков.
func parseMoneyFilter(
	value string,
) (*int64, error) {
	value = strings.TrimSpace(value)

	if value == "" {
		return nil, nil
	}

	value = strings.ReplaceAll(
		value, ",", ".",
	)

	parts := strings.Split(value, ".")

	if len(parts) > 2 ||
		parts[0] == "" {
		return nil, errInvalidQuery
	}

	digitsOnly := func(s string) bool {
		if s == "" {
			return false
		}

		for _, ch := range s {
			if ch < '0' || ch > '9' {
				return false
			}
		}

		return true
	}

	if !digitsOnly(parts[0]) {
		return nil, errInvalidQuery
	}

	whole, err := strconv.ParseInt(
		parts[0], 10, 64,
	)
	if err != nil {
		return nil, errInvalidQuery
	}

	var fraction int64

	if len(parts) == 2 {
		if len(parts[1]) > 2 ||
			!digitsOnly(parts[1]) {
			return nil, errInvalidQuery
		}

		decimal := parts[1]

		if len(decimal) == 1 {
			decimal += "0"
		}

		fraction, err = strconv.ParseInt(
			decimal, 10, 64,
		)
		if err != nil {
			return nil, errInvalidQuery
		}
	}

	const maxInt64 = int64(1<<63 - 1)

	if whole > (maxInt64-fraction)/100 {
		return nil, errInvalidQuery
	}

	result := whole*100 + fraction

	return &result, nil
}

// parseOptionalID проверяет идентификатор.
// Пустое значение означает отсутствие фильтра.
func parseOptionalID(
	value string,
) (uint, error) {
	if value == "" {
		return 0, nil
	}

	number, err := strconv.ParseUint(
		value,
		10,
		63,
	)

	if err != nil ||
		number == 0 ||
		uint64(uint(number)) != number {
		return 0, errInvalidQuery
	}

	return uint(number), nil
}

func parseDateFilter(
	value string,
	endOfPeriod bool,
) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}

	date, err := time.Parse(
		"2006-01-02",
		value,
	)
	if err != nil ||
		date.Year() < 1900 ||
		date.Year() > 9998 {
		return nil, errInvalidQuery
	}

	// Конечная дата в форме включается
	// в выбранный пользователем период.
	// Репозиторий использует исключительную
	// верхнюю границу следующего дня.
	if endOfPeriod {
		date = date.AddDate(0, 0, 1)
	}

	return &date, nil
}

// readListQuery принимает только известные
// параметры поиска, фильтрации и пагинации.
func readListQuery(
	r *http.Request,
	options []sortOption,
	defaultSort string,
	defaultDirection string,
	extraKeys ...string,
) (url.Values, repositories.PageRequest, error) {
	raw, err := url.ParseQuery(
		r.URL.RawQuery,
	)
	if err != nil {
		return nil,
			repositories.PageRequest{},
			errInvalidQuery
	}

	keys := []string{
		"q",
		"sort",
		"direction",
		"page",
		"size",
	}

	keys = append(keys, extraKeys...)

	query := make(url.Values)

	for _, key := range keys {
		values, exists := raw[key]

		if !exists {
			continue
		}

		if len(values) != 1 {
			return nil,
				repositories.PageRequest{},
				errInvalidQuery
		}

		value := values[0]

		if !utf8.ValidString(value) ||
			utf8.RuneCountInString(value) > 255 {
			return nil,
				repositories.PageRequest{},
				errInvalidQuery
		}

		for _, ch := range value {
			if unicode.IsControl(ch) {
				return nil,
					repositories.PageRequest{},
					errInvalidQuery
			}
		}

		query.Set(
			key,
			strings.TrimSpace(value),
		)
	}

	sortField := query.Get("sort")

	if sortField == "" {
		sortField = defaultSort
	}

	sortAllowed := false

	for _, option := range options {
		if option.Key == sortField {
			sortAllowed = true
			break
		}
	}

	if !sortAllowed {
		return nil,
			repositories.PageRequest{},
			errInvalidQuery
	}

	direction := query.Get("direction")

	if direction == "" {
		direction = defaultDirection
	}

	if direction != "asc" &&
		direction != "desc" {
		return nil,
			repositories.PageRequest{},
			errInvalidQuery
	}

	query.Set("sort", sortField)
	query.Set("direction", direction)

	page := repositories.PageRequest{}

	if value := query.Get("page"); value != "" {
		page.Number, err = strconv.Atoi(value)

		if err != nil {
			return nil,
				repositories.PageRequest{},
				errInvalidQuery
		}
	}

	if value := query.Get("size"); value != "" {
		page.Size, err = strconv.Atoi(value)

		if err != nil {
			return nil,
				repositories.PageRequest{},
				errInvalidQuery
		}
	}

	return query, page.Normalize(), nil
}

// pageURL сохраняет текущие фильтры при
// переходе на другую страницу списка.
func pageURL(
	path string,
	query url.Values,
	number int,
	size int,
) string {
	values := make(url.Values, len(query))

	for key, items := range query {
		values[key] = items
	}

	values.Set(
		"page",
		strconv.Itoa(number),
	)

	values.Set(
		"size",
		strconv.Itoa(size),
	)

	return path + "?" + values.Encode()
}

func applyPageInfo(
	data *catalogPageData,
	path string,
	query url.Values,
	info repositories.PageInfo,
) {
	data.Page = info
	data.Filter = query

	if info.HasPrevious() {
		data.PreviousURL = pageURL(
			path,
			query,
			info.Number-1,
			info.Size,
		)
	}

	if info.HasNext() {
		data.NextURL = pageURL(
			path,
			query,
			info.Number+1,
			info.Size,
		)
	}
}

// catalogError преобразует известные ошибки
// бизнес-логики в безопасные HTTP-ответы.
func catalogError(
	w http.ResponseWriter,
	r *http.Request,
	err error,
	backURL string,
) {
	data := newCatalogData(r)
	data.BackURL = backURL

	status := http.StatusInternalServerError

	var validation *services.ValidationError

	switch {
	case errors.Is(err, services.ErrUnauthorized):
		unauthorizedResponse(w, r)
		return

	case errors.Is(err, errInvalidQuery):
		status = http.StatusBadRequest
		data.ErrorMessage =
			"Проверьте параметры запроса"

	case errors.As(err, &validation):
		status = http.StatusUnprocessableEntity
		data.ErrorMessage =
			"Проверьте введённые значения и фильтры"

	case errors.Is(err, services.ErrForbidden):
		status = http.StatusForbidden
		data.ErrorMessage =
			"Недостаточно прав для выполнения операции"

	case errors.Is(err, repositories.ErrNotFound):
		status = http.StatusNotFound
		data.ErrorMessage =
			"Запрашиваемая запись не найдена"

	case errors.Is(err, services.ErrCarUnavailable):
		status = http.StatusConflict
		data.ErrorMessage =
			"Автомобиль недоступен для аренды"

	case errors.Is(err, services.ErrActiveRental):
		status = http.StatusConflict
		data.ErrorMessage =
			"У вас уже есть активная аренда"

	case errors.Is(err, services.ErrRentalCompleted):
		status = http.StatusConflict
		data.ErrorMessage =
			"Эта аренда уже завершена"

	case errors.Is(err, services.ErrInvalidState):
		status = http.StatusConflict
		data.ErrorMessage =
			"Операция невозможна в текущем состоянии"

	case errors.Is(err, repositories.ErrReferenced):
		status = http.StatusConflict
		data.ErrorMessage =
			"Нельзя удалить или изменить запись: " +
				"она связана с другими данными"

	case errors.Is(err, repositories.ErrDuplicate):
		status = http.StatusConflict
		data.ErrorMessage =
			"Запись с такими данными уже существует"

	case errors.Is(err, repositories.ErrConstraint):
		status = http.StatusUnprocessableEntity
		data.ErrorMessage =
			"Операция нарушает ограничения данных"

	default:
		data.ErrorMessage =
			"Внутренняя ошибка сервера"
	}

	renderAuthPage(
		w,
		r,
		"app-error",
		status,
		data,
	)
}

// requireClientRoute запрещает административным
// аккаунтам выполнять клиентские операции.
func requireClientRoute(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			identity, ok :=
				identityFromRequest(r)

			if !ok {
				unauthorizedResponse(w, r)
				return
			}

			if identity.Role != models.RoleUser {
				catalogError(
					w, r,
					services.ErrForbidden,
					"/cars",
				)

				return
			}

			next.ServeHTTP(w, r)
		},
	)
}

// loadCatalogReferences получает справочники
// для фильтров автопарка обеих ролей.
func (s *Server) loadCatalogReferences(
	r *http.Request,
	data *catalogPageData,
) error {
	if s.services == nil ||
		s.services.Tariffs == nil ||
		s.services.Zones == nil {
		return services.ErrInvalidState
	}

	// Используем существующий механизм полной
	// постраничной загрузки справочников.
	references := adminPageData{
		catalogPageData: *data,
	}

	if err := s.loadCarReferences(
		r.Context(),
		&references,
	); err != nil {
		return err
	}

	data.FilterTariffs = references.Tariffs
	data.FilterZones = references.Zones

	return nil
}

// carsPage показывает автопарк с поиском,
// фильтрацией и серверной пагинацией.
func (s *Server) carsPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.services == nil ||
		s.services.Cars == nil {
		internalError(w)
		return
	}

	data := newCatalogData(r)

	query, page, err := readListQuery(
		r,
		carSortOptions,
		"id",
		"asc",
		"status",
		"zone_id",
		"tariff_id",
		"min_price",
		"max_price",
	)
	if err != nil {
		catalogError(w, r, err, "/cars")
		return
	}

	zoneID, err := parseOptionalID(
		query.Get("zone_id"),
	)
	if err != nil {
		catalogError(w, r, err, "/cars")
		return
	}

	tariffID, err := parseOptionalID(
		query.Get("tariff_id"),
	)
	if err != nil {
		catalogError(w, r, err, "/cars")
		return
	}

	minPrice, err := parseMoneyFilter(
		query.Get("min_price"),
	)
	if err != nil {
		catalogError(w, r, err, "/cars")
		return
	}

	maxPrice, err := parseMoneyFilter(
		query.Get("max_price"),
	)
	if err != nil {
		catalogError(w, r, err, "/cars")
		return
	}

	result, err := s.services.Cars.ListPage(
		r.Context(),
		data.Identity.UserID,
		repositories.CarFilter{
			Query:     query.Get("q"),
			Status:    query.Get("status"),
			ZoneID:    zoneID,
			TariffID:  tariffID,
			MinPrice:  minPrice,
			MaxPrice:  maxPrice,
			Sort:      query.Get("sort"),
			Direction: query.Get("direction"),
			Page:      page,
		},
	)
	if err != nil {
		catalogError(w, r, err, "/cars")
		return
	}

	data.Cars = result.Items
	data.SortOptions = carSortOptions

	applyPageInfo(
		&data,
		"/cars",
		query,
		result.PageInfo,
	)

	if err := s.loadCatalogReferences(
		r,
		&data,
	); err != nil {
		catalogError(
			w, r, err, "/cars",
		)
		return
	}

	renderAuthPage(
		w, r,
		"cars",
		http.StatusOK,
		data,
	)
}

// carPage показывает сведения об автомобиле.
func (s *Server) carPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.services == nil ||
		s.services.Cars == nil ||
		s.services.Rentals == nil {
		internalError(w)
		return
	}

	id, err := parseOptionalID(
		r.PathValue("id"),
	)
	if err != nil || id == 0 {
		catalogError(
			w, r,
			repositories.ErrNotFound,
			"/cars",
		)

		return
	}

	data := newCatalogData(r)

	car, err := s.services.Cars.Get(
		r.Context(),
		data.Identity.UserID,
		id,
	)
	if err != nil {
		catalogError(w, r, err, "/cars")
		return
	}

	data.Car = car

	if !data.IsAdmin {
		data.Active, err =
			s.services.Rentals.Active(
				r.Context(),
				data.Identity.UserID,
			)

		if err != nil {
			catalogError(w, r, err, "/cars")
			return
		}
	}

	renderAuthPage(
		w, r,
		"car",
		http.StatusOK,
		data,
	)
}

// rentalsPage показывает историю аренд.
// Ограничение клиентских данных выполняется
// внутри существующего RentalService.
func (s *Server) rentalsPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.services == nil ||
		s.services.Rentals == nil {
		internalError(w)
		return
	}

	data := newCatalogData(r)

	options := rentalSortOptions

	if !data.IsAdmin {
		options = rentalSortOptions[:len(rentalSortOptions)-1]
	}

	query, page, err := readListQuery(
		r,
		options,
		"started_at",
		"desc",
		"status",
		"car_id",
		"user_id",
		"date_from",
		"date_to",
	)
	if err != nil {
		catalogError(w, r, err, "/rentals")
		return
	}

	carID, err := parseOptionalID(
		query.Get("car_id"),
	)
	if err != nil {
		catalogError(w, r, err, "/rentals")
		return
	}

	var userID uint

	if data.IsAdmin {
		userID, err = parseOptionalID(
			query.Get("user_id"),
		)
		if err != nil {
			catalogError(
				w, r, err, "/rentals",
			)

			return
		}
	} else {
		query.Del("user_id")
	}

	from, err := parseDateFilter(
		query.Get("date_from"),
		false,
	)
	if err != nil {
		catalogError(w, r, err, "/rentals")
		return
	}

	to, err := parseDateFilter(
		query.Get("date_to"),
		true,
	)
	if err != nil {
		catalogError(w, r, err, "/rentals")
		return
	}

	result, err := s.services.Rentals.ListPage(
		r.Context(),
		data.Identity.UserID,
		repositories.RentalFilter{
			UserID:    userID,
			CarID:     carID,
			Query:     query.Get("q"),
			Status:    query.Get("status"),
			DateFrom:  from,
			DateTo:    to,
			Sort:      query.Get("sort"),
			Direction: query.Get("direction"),
			Page:      page,
		},
	)
	if err != nil {
		catalogError(w, r, err, "/rentals")
		return
	}

	data.Rentals = result.Items
	data.SortOptions = options

	if !data.IsAdmin {
		data.Active, err =
			s.services.Rentals.Active(
				r.Context(),
				data.Identity.UserID,
			)

		if err != nil {
			catalogError(
				w, r, err, "/rentals",
			)

			return
		}
	}

	applyPageInfo(
		&data,
		"/rentals",
		query,
		result.PageInfo,
	)

	data.ServerTimeMillis = time.Now().UnixMilli()

	renderAuthPage(
		w, r,
		"rentals",
		http.StatusOK,
		data,
	)
}

func (s *Server) rentalPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.services == nil ||
		s.services.Rentals == nil {
		internalError(w)
		return
	}

	id, err := parseOptionalID(
		r.PathValue("id"),
	)
	if err != nil || id == 0 {
		catalogError(
			w, r,
			repositories.ErrNotFound,
			"/rentals",
		)

		return
	}

	data := newCatalogData(r)

	data.Rental, err =
		s.services.Rentals.Get(
			r.Context(),
			data.Identity.UserID,
			id,
		)

	if err != nil {
		catalogError(w, r, err, "/rentals")
		return
	}

	data.ServerTimeMillis = time.Now().UnixMilli()

	renderAuthPage(
		w, r,
		"rental",
		http.StatusOK,
		data,
	)
}

// startRental начинает аренду от имени
// пользователя проверенной серверной сессии.
func (s *Server) startRental(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.services == nil ||
		s.services.Rentals == nil {
		internalError(w)
		return
	}

	value, ok := postField(r, "car_id")

	id, err := parseOptionalID(value)

	if !ok || err != nil || id == 0 {
		catalogError(
			w, r,
			errInvalidQuery,
			"/cars",
		)

		return
	}

	identity, _ := identityFromRequest(r)

	rental, err := s.services.Rentals.Start(
		r.Context(),
		identity.UserID,
		id,
	)
	if err != nil {
		catalogError(w, r, err, "/cars")
		return
	}

	http.Redirect(
		w,
		r,
		fmt.Sprintf("/rentals/%d", rental.ID),
		http.StatusSeeOther,
	)
}

// finishRental завершает собственную аренду.
// Стоимость определяется исключительно сервисом.
func (s *Server) finishRental(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.services == nil ||
		s.services.Rentals == nil {
		internalError(w)
		return
	}

	id, err := parseOptionalID(
		r.PathValue("id"),
	)
	if err != nil || id == 0 {
		catalogError(
			w, r,
			repositories.ErrNotFound,
			"/rentals",
		)

		return
	}

	identity, _ := identityFromRequest(r)

	_, err = s.services.Rentals.Finish(
		r.Context(),
		identity.UserID,
		id,
	)
	if err != nil {
		catalogError(
			w, r, err, "/rentals",
		)

		return
	}

	http.Redirect(
		w,
		r,
		fmt.Sprintf("/rentals/%d", id),
		http.StatusSeeOther,
	)
}
