package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"carsharing/internal/models"
	"carsharing/internal/repositories"
)

func TestMoneyFilter(t *testing.T) {
	tests := []struct {
		input string
		want  int64
		valid bool
		empty bool
	}{
		{"", 0, true, true},
		{"0", 0, true, false},
		{"12", 1200, true, false},
		{"12.5", 1250, true, false},
		{"12,34", 1234, true, false},
		{"0.01", 1, true, false},
		{" 15 ", 1500, true, false},
		{"-1", 0, false, false},
		{"+1", 0, false, false},
		{"1.001", 0, false, false},
		{"1.", 0, false, false},
		{".5", 0, false, false},
		{"abc", 0, false, false},
		{"92233720368547758.07",
			1<<63 - 1, true, false},
		{"92233720368547758.08",
			0, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			value, err := parseMoneyFilter(
				tt.input,
			)

			if (err == nil) != tt.valid {
				t.Fatalf(
					"unexpected error: %v",
					err,
				)
			}

			if !tt.valid {
				return
			}

			if tt.empty {
				if value != nil {
					t.Error(
						"expected nil",
					)
				}

				return
			}

			if value == nil ||
				*value != tt.want {
				t.Error(
					"incorrect money value",
				)
			}
		})
	}
}

func TestCatalogDateFilter(t *testing.T) {
	from, err := parseDateFilter(
		"2026-12-10",
		false,
	)
	if err != nil {
		t.Fatal(err)
	}

	to, err := parseDateFilter(
		"2026-12-10",
		true,
	)
	if err != nil {
		t.Fatal(err)
	}

	if from.Format("2006-01-02") !=
		"2026-12-10" ||
		to.Format("2006-01-02") !=
			"2026-12-11" {
		t.Error(
			"incorrect date boundaries",
		)
	}

	if _, err := parseDateFilter(
		"2026-02-30",
		false,
	); err == nil {
		t.Error(
			"invalid calendar date accepted",
		)
	}
}

func TestCatalogQuery(t *testing.T) {
	tests := []struct {
		query string
		valid bool
	}{
		{"", true},
		{"?q=Kia&sort=price&direction=desc", true},
		{"?page=2&size=3", true},
		{"?page=-1&size=1000", true},
		{"?page=abc", false},
		{"?sort=unknown", false},
		{"?direction=invalid", false},
		{"?q=Kia&q=Rio", false},
		{"?q=%FF", false},
		{"?q=%00", false},
		{"?q=%ZZ", false},
		{"?actorID=999", true},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			r := httptest.NewRequest(
				http.MethodGet,
				"http://127.0.0.1:8080/cars"+
					tt.query,
				nil,
			)

			values, page, err :=
				readListQuery(
					r,
					carSortOptions,
					"id",
					"asc",
				)

			if (err == nil) != tt.valid {
				t.Fatalf(
					"unexpected error: %v",
					err,
				)
			}

			if !tt.valid {
				return
			}

			if page.Number < 1 ||
				page.Size < 1 ||
				page.Size >
					repositories.MaxPageSize {
				t.Error(
					"invalid normalized pagination",
				)
			}

			if values.Has("actorID") {
				t.Error(
					"unknown parameter preserved",
				)
			}
		})
	}
}

func TestPageURLPreservesFilters(t *testing.T) {
	query := url.Values{
		"q":         {"Kia Rio"},
		"sort":      {"price"},
		"direction": {"desc"},
		"page":      {"2"},
	}

	result := pageURL(
		"/cars",
		query,
		3,
		20,
	)

	parsed, err := url.Parse(result)
	if err != nil {
		t.Fatal(err)
	}

	if parsed.Path != "/cars" ||
		parsed.Query().Get("q") != "Kia Rio" ||
		parsed.Query().Get("sort") != "price" ||
		parsed.Query().Get("direction") != "desc" ||
		parsed.Query().Get("page") != "3" ||
		parsed.Query().Get("size") != "20" {
		t.Error(
			"pagination URL lost filters",
		)
	}

	if query.Get("page") != "2" {
		t.Error(
			"original query was modified",
		)
	}
}

func TestProtectedCatalogRoutes(t *testing.T) {
	server := newServer(nil, nil)

	tests := []struct {
		method string
		path   string
		status int
	}{
		{
			http.MethodGet,
			"/cars",
			http.StatusSeeOther,
		},
		{
			http.MethodGet,
			"/cars/1",
			http.StatusSeeOther,
		},
		{
			http.MethodGet,
			"/rentals",
			http.StatusSeeOther,
		},
		{
			http.MethodGet,
			"/rentals/1",
			http.StatusSeeOther,
		},
		{
			http.MethodPost,
			"/rentals/start",
			http.StatusUnauthorized,
		},
		{
			http.MethodPost,
			"/rentals/1/finish",
			http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(
			tt.method+" "+tt.path,
			func(t *testing.T) {
				r := httptest.NewRequest(
					tt.method,
					"http://127.0.0.1:8080"+
						tt.path,
					nil,
				)

				w := httptest.NewRecorder()

				server.Handler().
					ServeHTTP(w, r)

				if w.Code != tt.status {
					t.Errorf(
						"status %d, want %d",
						w.Code,
						tt.status,
					)
				}
			},
		)
	}
}

func TestAdministratorCannotRent(t *testing.T) {
	auth := &fakeHTTPAuth{
		session: fakeSession(
			models.RoleAdmin,
		),
	}

	server := newServer(nil, auth)

	for _, path := range []string{
		"/rentals/start",
		"/rentals/1/finish",
	} {
		t.Run(path, func(t *testing.T) {
			r := authFormRequest(
				path,
				url.Values{
					"csrf_token": {
						testCSRFToken(),
					},
					"car_id": {"1"},
				},
				sessionCookieName,
				testToken(),
			)

			w := httptest.NewRecorder()

			server.Handler().
				ServeHTTP(w, r)

			if w.Code !=
				http.StatusForbidden {
				t.Errorf(
					"unexpected status %d",
					w.Code,
				)
			}
		})
	}
}

func TestRentalRoutesRequireCSRF(t *testing.T) {
	auth := &fakeHTTPAuth{
		session: fakeSession(
			models.RoleUser,
		),
	}

	server := newServer(nil, auth)

	for _, path := range []string{
		"/rentals/start",
		"/rentals/1/finish",
	} {
		t.Run(path, func(t *testing.T) {
			r := authFormRequest(
				path,
				url.Values{
					"csrf_token": {
						"incorrect",
					},
					"car_id": {"1"},
				},
				sessionCookieName,
				testToken(),
			)

			w := httptest.NewRecorder()

			server.Handler().
				ServeHTTP(w, r)

			if w.Code !=
				http.StatusForbidden {
				t.Errorf(
					"unexpected status %d",
					w.Code,
				)
			}
		})
	}
}

func TestCatalogTemplateEscaping(t *testing.T) {
	data := catalogPageData{
		Identity: requestIdentity{
			UserID: 42,
			Role:   models.RoleUser,
		},

		CSRFToken: testCSRFToken(),

		Cars: []models.Car{
			{
				ID:    1,
				Brand: "<script>alert(1)</script>",
				Model: "Test",
				Tariff: models.Tariff{
					PricePerMinute: 1234,
				},
				Status: models.CarAvailable,
			},
		},

		Filter: url.Values{
			"q": {`"><script>alert(1)</script>`},
		},

		Page: repositories.PageInfo{
			Number:     1,
			Size:       20,
			Total:      1,
			TotalPages: 1,
		},

		SortOptions: carSortOptions,
	}

	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/cars",
		nil,
	)

	w := httptest.NewRecorder()

	renderAuthPage(
		w, r,
		"cars",
		http.StatusOK,
		data,
	)

	if w.Code != http.StatusOK {
		t.Fatalf(
			"template status %d",
			w.Code,
		)
	}

	body := w.Body.String()

	if strings.Contains(
		body,
		"<script>",
	) {
		t.Error(
			"unescaped user input",
		)
	}

	if !strings.Contains(
		body,
		"&lt;script&gt;",
	) {
		t.Error(
			"escaped text missing",
		)
	}

	if !strings.Contains(
		body,
		"12,34",
	) {
		t.Error(
			"incorrect money formatting",
		)
	}
}
