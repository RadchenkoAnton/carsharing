package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"carsharing/internal/models"
	"carsharing/internal/repositories"
)

func TestAdminIDRange(t *testing.T) {
	tests := []struct {
		input string
		valid bool
	}{
		{"", true},
		{"1", true},
		{"0", false},
		{"-1", false},
		{"abc", false},
		{"9223372036854775808", false},
		{"18446744073709551615", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			_, err := parseOptionalID(tt.input)

			if (err == nil) != tt.valid {
				t.Errorf(
					"unexpected error: %v",
					err,
				)
			}
		})
	}
}

func TestAdminCarForm(t *testing.T) {
	values := url.Values{
		"brand":        {"Kia"},
		"model":        {"Rio"},
		"plate_number": {"TEST-123"},
		"year":         {"2024"},
		"tariff_id":    {"1"},
		"zone_id":      {"2"},
		"status":       {"available"},
	}

	car, err := carFromAdminForm(values)
	if err != nil {
		t.Fatal(err)
	}

	if car.Brand != "Kia" ||
		car.Year != 2024 ||
		car.TariffID != 1 ||
		car.ZoneID != 2 {
		t.Error("incorrect car conversion")
	}

	values.Set("year", "invalid")
	values.Set("tariff_id", "0")

	if _, err := carFromAdminForm(values); err == nil {
		t.Error("invalid car fields accepted")
	}
}

func TestAdminTariffForm(t *testing.T) {
	values := url.Values{
		"name":             {"Тестовый тариф"},
		"description":      {"Описание"},
		"price_per_minute": {"15,75"},
	}

	tariff, err := tariffFromAdminForm(values)
	if err != nil {
		t.Fatal(err)
	}

	if tariff.PricePerMinute != 1575 {
		t.Error("incorrect tariff conversion")
	}

	for _, price := range []string{
		"",
		"abc",
		"1.001",
		"-1",
	} {
		t.Run(price, func(t *testing.T) {
			values.Set("price_per_minute", price)

			if _, err := tariffFromAdminForm(
				values,
			); err == nil {
				t.Error("invalid tariff accepted")
			}
		})
	}
}

func TestAdminFieldWhitelist(t *testing.T) {
	r := httptest.NewRequest(
		http.MethodPost,
		"http://127.0.0.1:8080/admin/zones/new",
		nil,
	)

	r.PostForm = url.Values{
		"name":        {"Зона"},
		"description": {"Описание"},
		"actorID":     {"999"},
		"id":          {"123"},
	}

	values, err := readAdminFields(r, "zones")
	if err != nil {
		t.Fatal(err)
	}

	if values.Has("actorID") ||
		values.Has("id") ||
		len(values) != 2 {
		t.Error("unexpected fields preserved")
	}

	r.PostForm.Add("name", "Дубликат")

	if _, err := readAdminFields(r, "zones"); err == nil {
		t.Error("duplicate field accepted")
	}

	r.PostForm.Set("name", string([]byte{0xff}))

	if _, err := readAdminFields(r, "zones"); err == nil {
		t.Error("invalid UTF-8 accepted")
	}
}

func TestCollectReferencePages(t *testing.T) {
	var calls []int

	items, err := collectReferencePages(
		context.Background(),
		func(
			ctx context.Context,
			request repositories.PageRequest,
		) (*repositories.PageResult[int], error) {
			calls = append(calls, request.Number)

			if request.Size != repositories.MaxPageSize {
				t.Error("unexpected page size")
			}

			info := repositories.PageInfo{
				Number:     request.Number,
				Size:       request.Size,
				Total:      205,
				TotalPages: 3,
			}

			count := 100

			if request.Number == 3 {
				count = 5
			}

			start := (request.Number - 1) * 100

			pageItems := make([]int, count)

			for i := range pageItems {
				pageItems[i] = start + i + 1
			}

			return &repositories.PageResult[int]{
				PageInfo: info,
				Items:    pageItems,
			}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(items) != 205 ||
		len(calls) != 3 ||
		items[0] != 1 ||
		items[204] != 205 {
		t.Error("reference records were truncated")
	}
}

func TestAdminRoutesAccess(t *testing.T) {
	routes := []struct {
		method string
		path   string
	}{
		{"GET", "/admin/cars"},
		{"GET", "/admin/cars/new"},
		{"POST", "/admin/cars/new"},
		{"GET", "/admin/cars/1/edit"},
		{"POST", "/admin/cars/1/edit"},
		{"POST", "/admin/cars/1/delete"},
		{"GET", "/admin/tariffs"},
		{"GET", "/admin/tariffs/new"},
		{"POST", "/admin/tariffs/new"},
		{"GET", "/admin/tariffs/1/edit"},
		{"POST", "/admin/tariffs/1/edit"},
		{"POST", "/admin/tariffs/1/delete"},
		{"GET", "/admin/zones"},
		{"GET", "/admin/zones/new"},
		{"POST", "/admin/zones/new"},
		{"GET", "/admin/zones/1/edit"},
		{"POST", "/admin/zones/1/edit"},
		{"POST", "/admin/zones/1/delete"},
	}

	guest := newServer(nil, nil)

	client := newServer(
		nil,
		&fakeHTTPAuth{
			session: fakeSession(models.RoleUser),
		},
	)

	for _, route := range routes {
		t.Run(
			route.method+" "+route.path,
			func(t *testing.T) {
				r := httptest.NewRequest(
					route.method,
					"http://127.0.0.1:8080"+route.path,
					nil,
				)

				w := httptest.NewRecorder()

				guest.Handler().ServeHTTP(w, r)

				want := http.StatusSeeOther

				if route.method == http.MethodPost {
					want = http.StatusUnauthorized
				}

				if w.Code != want {
					t.Errorf(
						"guest status %d, want %d",
						w.Code, want,
					)
				}

				r = httptest.NewRequest(
					route.method,
					"http://127.0.0.1:8080"+route.path,
					nil,
				)

				r.AddCookie(&http.Cookie{
					Name:  sessionCookieName,
					Value: testToken(),
				})

				w = httptest.NewRecorder()

				client.Handler().ServeHTTP(w, r)

				if w.Code != http.StatusForbidden {
					t.Errorf(
						"client status %d, want 403",
						w.Code,
					)
				}
			},
		)
	}
}

func TestAdminRoutesRequireCSRF(t *testing.T) {
	server := newServer(
		nil,
		&fakeHTTPAuth{
			session: fakeSession(models.RoleAdmin),
		},
	)

	for _, kind := range []string{
		"cars",
		"tariffs",
		"zones",
	} {
		for _, suffix := range []string{
			"/new",
			"/1/edit",
			"/1/delete",
		} {
			path := "/admin/" + kind + suffix

			t.Run(path, func(t *testing.T) {
				r := authFormRequest(
					path,
					url.Values{
						"csrf_token": {"invalid"},
					},
					sessionCookieName,
					testToken(),
				)

				w := httptest.NewRecorder()

				server.Handler().ServeHTTP(w, r)

				if w.Code != http.StatusForbidden {
					t.Errorf(
						"status %d, want 403",
						w.Code,
					)
				}
			})
		}
	}
}

func TestAdminDeleteRejectsGET(t *testing.T) {
	server := newServer(nil, nil)

	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/admin/cars/1/delete",
		nil,
	)

	w := httptest.NewRecorder()

	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("unexpected status %d", w.Code)
	}
}

func TestAdminTemplates(t *testing.T) {
	data := adminPageData{
		catalogPageData: catalogPageData{
			Identity: requestIdentity{
				UserID:   42,
				FullName: "Администратор",
				Role:     models.RoleAdmin,
			},
			IsAdmin:   true,
			CSRFToken: testCSRFToken(),
			Filter:    make(url.Values),
			Page: repositories.PageInfo{
				Number:     1,
				Size:       20,
				Total:      1,
				TotalPages: 1,
			},
		},
		Kind:    "cars",
		Title:   "Добавление автомобиля",
		FormURL: "/admin/cars/new",
		ListURL: "/cars",
		Values: url.Values{
			"brand":     {"<script>alert(1)</script>"},
			"tariff_id": {"1"},
			"zone_id":   {"1"},
		},
		Tariffs: []models.Tariff{
			{
				ID:             1,
				Name:           "Тестовый тариф",
				PricePerMinute: 1234,
			},
		},
		Zones: []models.Zone{
			{
				ID:   1,
				Name: "Тестовая зона",
			},
		},
	}

	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/admin/cars/new",
		nil,
	)

	w := httptest.NewRecorder()

	renderAuthPage(
		w, r,
		"admin-form",
		http.StatusOK,
		data,
	)

	if w.Code != http.StatusOK {
		t.Fatalf("template status %d", w.Code)
	}

	body := w.Body.String()

	for _, expected := range []string{
		"&lt;script&gt;",
		"Тестовый тариф",
		"Тестовая зона",
		"12,34",
		`name="tariff_id"`,
		`name="zone_id"`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("missing %q", expected)
		}
	}

	if strings.Contains(body, "<script>") {
		t.Error("unescaped user input")
	}

	for _, kind := range []string{
		"tariffs",
		"zones",
	} {
		t.Run(kind, func(t *testing.T) {
			data.Kind = kind
			data.ListURL = "/admin/" + kind
			data.SortOptions = zoneSortOptions

			w := httptest.NewRecorder()

			renderAuthPage(
				w, r,
				"admin-list",
				http.StatusOK,
				data,
			)

			if w.Code != http.StatusOK {
				t.Errorf(
					"list template status %d",
					w.Code,
				)
			}
		})
	}
}
