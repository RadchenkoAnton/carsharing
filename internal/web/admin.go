package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"

	"carsharing/internal/models"
	"carsharing/internal/repositories"
	"carsharing/internal/services"
)

var tariffSortOptions = []sortOption{
	{"id", "Номер записи"},
	{"name", "Название"},
	{"price", "Стоимость минуты"},
}

var zoneSortOptions = []sortOption{
	{"id", "Номер записи"},
	{"name", "Название"},
}

// adminPageData объединяет общие сведения страницы
// и данные административных форм.
type adminPageData struct {
	catalogPageData

	Kind    string
	Title   string
	FormURL string
	ListURL string
	ID      uint
	Values  url.Values
	Fields  map[string]string
	Tariffs []models.Tariff
	Zones   []models.Zone
}

func adminKindName(kind string) string {
	switch kind {
	case "cars":
		return "Автомобиль"
	case "tariffs":
		return "Тариф"
	case "zones":
		return "Зона размещения"
	default:
		return ""
	}
}

func adminListURL(kind string) string {
	if kind == "cars" {
		return "/cars"
	}

	return "/admin/" + kind
}

func newAdminData(
	r *http.Request,
	kind string,
	id uint,
) adminPageData {
	data := adminPageData{
		catalogPageData: newCatalogData(r),
		Kind:            kind,
		ID:              id,
		ListURL:         adminListURL(kind),
		Values:          make(url.Values),
		Fields:          make(map[string]string),
	}

	if id == 0 {
		data.Title = adminKindName(kind) +
			" — добавление"
		data.FormURL = "/admin/" + kind + "/new"
	} else {
		data.Title = adminKindName(kind) +
			" — редактирование"
		data.FormURL = fmt.Sprintf(
			"/admin/%s/%d/edit",
			kind,
			id,
		)
	}

	return data
}

// adminReady проверяет наличие сервисов,
// необходимых административным обработчикам.
func (s *Server) adminReady() bool {
	return s.services != nil &&
		s.services.Cars != nil &&
		s.services.Tariffs != nil &&
		s.services.Zones != nil
}

// collectReferencePages получает все страницы
// справочника для формирования выпадающего списка.
//
// Обычный List ограничен первой страницей,
// поэтому его нельзя использовать для этого назначения.
func collectReferencePages[T any](
	ctx context.Context,
	load func(
		context.Context,
		repositories.PageRequest,
	) (*repositories.PageResult[T], error),
) ([]T, error) {
	items := make([]T, 0)

	var totalPages int64

	for number := 1; ; number++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		result, err := load(
			ctx,
			repositories.PageRequest{
				Number: number,
				Size:   repositories.MaxPageSize,
			},
		)
		if err != nil {
			return nil, err
		}

		if result == nil {
			return nil, services.ErrInvalidState
		}

		if number == 1 {
			totalPages = result.TotalPages
		}

		// Если справочник уменьшился во время чтения,
		// не добавляем повторно последнюю страницу.
		if result.Number != number {
			break
		}

		items = append(items, result.Items...)

		if int64(number) >= totalPages ||
			!result.HasNext() {
			break
		}
	}

	return items, nil
}

// loadCarReferences получает справочники для
// создания и редактирования автомобиля.
func (s *Server) loadCarReferences(
	ctx context.Context,
	data *adminPageData,
) error {
	actorID := data.Identity.UserID

	tariffs, err := collectReferencePages(
		ctx,
		func(
			ctx context.Context,
			page repositories.PageRequest,
		) (*repositories.PageResult[models.Tariff], error) {
			return s.services.Tariffs.ListPage(
				ctx,
				actorID,
				repositories.TariffFilter{
					Sort:      "name",
					Direction: "asc",
					Page:      page,
				},
			)
		},
	)
	if err != nil {
		return err
	}

	zones, err := collectReferencePages(
		ctx,
		func(
			ctx context.Context,
			page repositories.PageRequest,
		) (*repositories.PageResult[models.Zone], error) {
			return s.services.Zones.ListPage(
				ctx,
				actorID,
				repositories.ZoneFilter{
					Sort:      "name",
					Direction: "asc",
					Page:      page,
				},
			)
		},
	)
	if err != nil {
		return err
	}

	data.Tariffs = tariffs
	data.Zones = zones

	return nil
}

// adminList отображает административные справочники.
// Для автомобилей используется существующий автопарк.
func (s *Server) adminList(
	w http.ResponseWriter,
	r *http.Request,
) {
	kind := r.PathValue("kind")

	if adminKindName(kind) == "" {
		catalogError(
			w, r,
			repositories.ErrNotFound,
			"/",
		)
		return
	}

	if !s.adminReady() {
		internalError(w)
		return
	}

	if kind == "cars" {
		http.Redirect(
			w, r,
			"/cars",
			http.StatusSeeOther,
		)
		return
	}

	data := newAdminData(r, kind, 0)
	actorID := data.Identity.UserID

	switch kind {
	case "tariffs":
		data.Title = "Управление тарифами"
		data.SortOptions = tariffSortOptions

		query, page, err := readListQuery(
			r,
			tariffSortOptions,
			"name",
			"asc",
			"min_price",
			"max_price",
		)
		if err != nil {
			catalogError(w, r, err, data.ListURL)
			return
		}

		minPrice, err := parseMoneyFilter(
			query.Get("min_price"),
		)
		if err != nil {
			catalogError(w, r, err, data.ListURL)
			return
		}

		maxPrice, err := parseMoneyFilter(
			query.Get("max_price"),
		)
		if err != nil {
			catalogError(w, r, err, data.ListURL)
			return
		}

		result, err := s.services.Tariffs.ListPage(
			r.Context(),
			actorID,
			repositories.TariffFilter{
				Query:     query.Get("q"),
				MinPrice:  minPrice,
				MaxPrice:  maxPrice,
				Sort:      query.Get("sort"),
				Direction: query.Get("direction"),
				Page:      page,
			},
		)
		if err != nil {
			catalogError(w, r, err, data.ListURL)
			return
		}

		data.Tariffs = result.Items

		applyPageInfo(
			&data.catalogPageData,
			data.ListURL,
			query,
			result.PageInfo,
		)

	case "zones":
		data.Title = "Управление зонами"
		data.SortOptions = zoneSortOptions

		query, page, err := readListQuery(
			r,
			zoneSortOptions,
			"name",
			"asc",
		)
		if err != nil {
			catalogError(w, r, err, data.ListURL)
			return
		}

		result, err := s.services.Zones.ListPage(
			r.Context(),
			actorID,
			repositories.ZoneFilter{
				Query:     query.Get("q"),
				Sort:      query.Get("sort"),
				Direction: query.Get("direction"),
				Page:      page,
			},
		)
		if err != nil {
			catalogError(w, r, err, data.ListURL)
			return
		}

		data.Zones = result.Items

		applyPageInfo(
			&data.catalogPageData,
			data.ListURL,
			query,
			result.PageInfo,
		)
	}

	renderAuthPage(
		w, r,
		"admin-list",
		http.StatusOK,
		data,
	)
}

// fillAdminValues загружает существующие значения
// для формы редактирования.
func (s *Server) fillAdminValues(
	ctx context.Context,
	data *adminPageData,
) error {
	actorID := data.Identity.UserID

	switch data.Kind {
	case "cars":
		car, err := s.services.Cars.Get(
			ctx, actorID, data.ID,
		)
		if err != nil {
			return err
		}

		if car.Status == models.CarRented {
			return services.ErrInvalidState
		}

		data.Values.Set("brand", car.Brand)
		data.Values.Set("model", car.Model)
		data.Values.Set(
			"plate_number",
			car.PlateNumber,
		)
		data.Values.Set(
			"year",
			strconv.Itoa(car.Year),
		)
		data.Values.Set(
			"tariff_id",
			strconv.FormatUint(
				uint64(car.TariffID), 10,
			),
		)
		data.Values.Set(
			"zone_id",
			strconv.FormatUint(
				uint64(car.ZoneID), 10,
			),
		)
		data.Values.Set("status", car.Status)

	case "tariffs":
		tariff, err := s.services.Tariffs.Get(
			ctx, actorID, data.ID,
		)
		if err != nil {
			return err
		}

		data.Values.Set("name", tariff.Name)
		data.Values.Set(
			"description",
			tariff.Description,
		)
		data.Values.Set(
			"price_per_minute",
			formatMoney(tariff.PricePerMinute),
		)

	case "zones":
		zone, err := s.services.Zones.Get(
			ctx, actorID, data.ID,
		)
		if err != nil {
			return err
		}

		data.Values.Set("name", zone.Name)
		data.Values.Set(
			"description",
			zone.Description,
		)
	}

	return nil
}

// readAdminFields принимает только перечисленные
// поля и отклоняет их дублирование.
func readAdminFields(
	r *http.Request,
	kind string,
) (url.Values, error) {
	var keys []string

	switch kind {
	case "cars":
		keys = []string{
			"brand",
			"model",
			"plate_number",
			"year",
			"tariff_id",
			"zone_id",
			"status",
		}

	case "tariffs":
		keys = []string{
			"name",
			"description",
			"price_per_minute",
		}

	case "zones":
		keys = []string{
			"name",
			"description",
		}

	default:
		return nil, errInvalidQuery
	}

	values := make(url.Values)

	for _, key := range keys {
		value, ok := postField(r, key)

		if !ok || !utf8.ValidString(value) {
			return nil, errInvalidQuery
		}

		values.Set(key, value)
	}

	return values, nil
}

// carFromAdminForm преобразует поля HTTP-формы
// в модель. Предметная валидация остаётся в сервисе.
func carFromAdminForm(
	values url.Values,
) (models.Car, error) {
	validation := services.NewValidationError()

	year, err := strconv.Atoi(values.Get("year"))
	if err != nil {
		validation.Add(
			"year",
			"Укажите корректный год выпуска",
		)
	}

	tariffID, err := parseOptionalID(
		values.Get("tariff_id"),
	)
	if err != nil || tariffID == 0 {
		validation.Add(
			"tariff_id",
			"Выберите тариф",
		)
	}

	zoneID, err := parseOptionalID(
		values.Get("zone_id"),
	)
	if err != nil || zoneID == 0 {
		validation.Add(
			"zone_id",
			"Выберите зону размещения",
		)
	}

	if validation.HasErrors() {
		return models.Car{}, validation
	}

	return models.Car{
		Brand:       values.Get("brand"),
		Model:       values.Get("model"),
		PlateNumber: values.Get("plate_number"),
		Year:        year,
		TariffID:    tariffID,
		ZoneID:      zoneID,
		Status:      values.Get("status"),
	}, nil
}

// tariffFromAdminForm переводит рубли в копейки
// без использования чисел с плавающей точкой.
func tariffFromAdminForm(
	values url.Values,
) (models.Tariff, error) {
	price, err := parseMoneyFilter(
		values.Get("price_per_minute"),
	)

	if err != nil || price == nil {
		validation := services.NewValidationError()

		validation.Add(
			"price_per_minute",
			"Укажите корректную стоимость минуты",
		)

		return models.Tariff{}, validation
	}

	return models.Tariff{
		Name:           values.Get("name"),
		Description:    values.Get("description"),
		PricePerMinute: *price,
	}, nil
}

// saveAdminEntity вызывает существующий сервис
// создания или редактирования записи.
func (s *Server) saveAdminEntity(
	ctx context.Context,
	data *adminPageData,
) (string, error) {
	actorID := data.Identity.UserID

	switch data.Kind {
	case "cars":
		car, err := carFromAdminForm(data.Values)
		if err != nil {
			return "", err
		}

		if data.ID == 0 {
			created, err := s.services.Cars.Create(
				ctx, actorID, car,
			)
			if err != nil {
				return "", err
			}

			return fmt.Sprintf(
				"/cars/%d",
				created.ID,
			), nil
		}

		err = s.services.Cars.Update(
			ctx, actorID, data.ID, car,
		)
		if err != nil {
			return "", err
		}

		return fmt.Sprintf(
			"/cars/%d",
			data.ID,
		), nil

	case "tariffs":
		tariff, err := tariffFromAdminForm(
			data.Values,
		)
		if err != nil {
			return "", err
		}

		if data.ID == 0 {
			_, err = s.services.Tariffs.Create(
				ctx, actorID, tariff,
			)
		} else {
			err = s.services.Tariffs.Update(
				ctx, actorID, data.ID, tariff,
			)
		}

		return data.ListURL, err

	case "zones":
		zone := models.Zone{
			Name:        data.Values.Get("name"),
			Description: data.Values.Get("description"),
		}

		var err error

		if data.ID == 0 {
			_, err = s.services.Zones.Create(
				ctx, actorID, zone,
			)
		} else {
			err = s.services.Zones.Update(
				ctx, actorID, data.ID, zone,
			)
		}

		return data.ListURL, err
	}

	return "", repositories.ErrNotFound
}

// renderAdminForm загружает варианты справочников
// для формы автомобиля и выводит HTML.
func (s *Server) renderAdminForm(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	data adminPageData,
) {
	if data.Kind == "cars" {
		if err := s.loadCarReferences(
			r.Context(),
			&data,
		); err != nil {
			catalogError(
				w, r, err, data.ListURL,
			)
			return
		}
	}

	renderAuthPage(
		w, r,
		"admin-form",
		status,
		data,
	)
}

// adminForm обслуживает GET-формы и POST-сохранение.
// Проверки роли и CSRF выполняются маршрутизатором.
func (s *Server) adminForm(
	w http.ResponseWriter,
	r *http.Request,
) {
	kind := r.PathValue("kind")

	if adminKindName(kind) == "" {
		catalogError(
			w, r,
			repositories.ErrNotFound,
			"/",
		)
		return
	}

	if !s.adminReady() {
		internalError(w)
		return
	}

	var id uint

	if rawID := r.PathValue("id"); rawID != "" {
		parsed, err := parseOptionalID(rawID)

		if err != nil || parsed == 0 {
			catalogError(
				w, r,
				repositories.ErrNotFound,
				adminListURL(kind),
			)
			return
		}

		id = parsed
	}

	data := newAdminData(r, kind, id)

	if r.Method == http.MethodGet ||
		r.Method == http.MethodHead {
		if id != 0 {
			if err := s.fillAdminValues(
				r.Context(),
				&data,
			); err != nil {
				catalogError(
					w, r, err, data.ListURL,
				)
				return
			}
		} else if kind == "cars" {
			data.Values.Set(
				"status",
				models.CarAvailable,
			)
		}

		s.renderAdminForm(
			w, r,
			http.StatusOK,
			data,
		)
		return
	}

	values, err := readAdminFields(r, kind)
	if err != nil {
		catalogError(w, r, err, data.ListURL)
		return
	}

	data.Values = values

	destination, err := s.saveAdminEntity(
		r.Context(),
		&data,
	)

	if err != nil {
		var validation *services.ValidationError

		if errors.As(err, &validation) {
			data.Fields = validation.Fields

			s.renderAdminForm(
				w, r,
				http.StatusUnprocessableEntity,
				data,
			)
			return
		}

		catalogError(w, r, err, data.ListURL)
		return
	}

	http.Redirect(
		w, r,
		destination,
		http.StatusSeeOther,
	)
}

// adminDelete удаляет запись через соответствующий
// сервис. Связи проверяются сервисом и PostgreSQL.
func (s *Server) adminDelete(
	w http.ResponseWriter,
	r *http.Request,
) {
	kind := r.PathValue("kind")

	if adminKindName(kind) == "" {
		catalogError(
			w, r,
			repositories.ErrNotFound,
			"/",
		)
		return
	}

	if !s.adminReady() {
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
			adminListURL(kind),
		)
		return
	}

	identity, _ := identityFromRequest(r)

	switch kind {
	case "cars":
		err = s.services.Cars.Delete(
			r.Context(),
			identity.UserID,
			id,
		)

	case "tariffs":
		err = s.services.Tariffs.Delete(
			r.Context(),
			identity.UserID,
			id,
		)

	case "zones":
		err = s.services.Zones.Delete(
			r.Context(),
			identity.UserID,
			id,
		)
	}

	if err != nil {
		catalogError(
			w, r,
			err,
			adminListURL(kind),
		)
		return
	}

	http.Redirect(
		w, r,
		adminListURL(kind),
		http.StatusSeeOther,
	)
}
