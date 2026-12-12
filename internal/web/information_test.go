package web

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"carsharing/internal/models"
	"carsharing/internal/repositories"
	"carsharing/internal/services"
)

func TestFormatRevenue(t *testing.T) {
	tests := []struct {
		input string
		want  string
		valid bool
	}{
		{"0", "0,00", true},
		{"1", "0,01", true},
		{"9", "0,09", true},
		{"10", "0,10", true},
		{"99", "0,99", true},
		{"100", "1,00", true},
		{"1234", "12,34", true},
		{"0001234", "12,34", true},
		{
			"9223372036854775807",
			"92233720368547758,07",
			true,
		},
		{
			"9223372036854775808",
			"92233720368547758,08",
			true,
		},
		{
			"36893488147419103228",
			"368934881474191032,28",
			true,
		},
		{"", "", false},
		{"-1", "", false},
		{"+1", "", false},
		{"1.25", "", false},
		{"abc", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := formatRevenue(
				tt.input,
			)

			if (err == nil) != tt.valid {
				t.Fatalf(
					"unexpected error: %v",
					err,
				)
			}

			if tt.valid && got != tt.want {
				t.Errorf(
					"got %q, want %q",
					got,
					tt.want,
				)
			}
		})
	}
}

func TestFormatAverageDuration(t *testing.T) {
	tests := []struct {
		input float64
		want  string
		valid bool
	}{
		{0, "0,00", true},
		{1, "1,00", true},
		{12.3456, "12,35", true},
		{0.125, "0,12", true},
		{-1, "", false},
		{math.NaN(), "", false},
		{math.Inf(1), "", false},
		{math.Inf(-1), "", false},
	}

	for _, tt := range tests {
		got, err := formatAverageDuration(
			tt.input,
		)

		if (err == nil) != tt.valid {
			t.Errorf(
				"unexpected error for %v: %v",
				tt.input,
				err,
			)
		}

		if tt.valid && got != tt.want {
			t.Errorf(
				"got %q, want %q",
				got,
				tt.want,
			)
		}
	}
}

func informationRequest(
	role string,
	path string,
) *http.Request {
	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080"+path,
		nil,
	)

	ctx := context.WithValue(
		r.Context(),
		identityContextKey{},
		requestIdentity{
			UserID:    42,
			FullName:  "Тестовый пользователь",
			Role:      role,
			CSRFToken: testCSRFToken(),
		},
	)

	return r.WithContext(ctx)
}

func TestStatisticsFinancialAccess(t *testing.T) {
	tests := []struct {
		name           string
		role           string
		serviceAllowed bool
		wantFinance    bool
	}{
		{
			"client",
			models.RoleUser,
			false,
			false,
		},
		{
			"client with unexpected service flag",
			models.RoleUser,
			true,
			false,
		},
		{
			"administrator without service permission",
			models.RoleAdmin,
			false,
			false,
		},
		{
			"administrator",
			models.RoleAdmin,
			true,
			true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stats := &services.Statistics{
				Summary: repositories.StatsSummary{
					TotalUsers:             3,
					TotalCars:              8,
					AvailableCars:          7,
					MaintenanceCars:        1,
					TotalRentals:           2,
					CompletedRentals:       2,
					AverageDurationMinutes: 1.25,
					AverageCost:            1200,
					Revenue:                "9223372036854775808",
				},
				CanViewRevenue: tt.serviceAllowed,
			}

			r := informationRequest(
				tt.role,
				"/stats",
			)

			data, err := buildStatisticsPageData(
				r,
				stats,
			)
			if err != nil {
				t.Fatal(err)
			}

			if (data.Finance != nil) !=
				tt.wantFinance {
				t.Fatal(
					"incorrect financial access",
				)
			}

			if data.Summary.TotalUsers != 3 ||
				data.Summary.AverageDuration !=
					"1,25" {
				t.Error(
					"incorrect public statistics",
				)
			}

			w := httptest.NewRecorder()

			renderAuthPage(
				w, r,
				"statistics",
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

			hasRevenue := strings.Contains(
				body,
				`data-stat="revenue"`,
			)

			hasAverageCost := strings.Contains(
				body,
				`data-stat="average-cost"`,
			)

			if hasRevenue != tt.wantFinance ||
				hasAverageCost != tt.wantFinance {
				t.Error(
					"incorrect financial rendering",
				)
			}

			largeRevenue := "92233720368547758,08"

			if strings.Contains(
				body,
				largeRevenue,
			) != tt.wantFinance {
				t.Error(
					"incorrect revenue visibility",
				)
			}
		})
	}
}

func TestStatisticsTemplateEscaping(t *testing.T) {
	r := informationRequest(
		models.RoleUser,
		"/stats",
	)

	data, err := buildStatisticsPageData(
		r,
		&services.Statistics{
			Summary: repositories.StatsSummary{
				TotalUsers: 1,
				TotalCars:  8,
				Revenue:    "0",
			},
			Monthly: []repositories.MonthlyRental{
				{
					Month:       "2026-12",
					RentalCount: 3,
				},
			},
			Popular: []repositories.PopularCar{
				{
					CarID:       1,
					Brand:       "<script>alert(1)</script>",
					Model:       "Test",
					PlateNumber: "TEST-1",
					RentalCount: 3,
				},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()

	renderAuthPage(
		w, r,
		"statistics",
		http.StatusOK,
		data,
	)

	if w.Code != http.StatusOK {
		t.Fatalf(
			"unexpected status %d",
			w.Code,
		)
	}

	body := w.Body.String()

	if strings.Contains(body, "<script>") {
		t.Error("unescaped car name")
	}

	if !strings.Contains(
		body,
		"&lt;script&gt;",
	) {
		t.Error("escaped car name missing")
	}

	if !strings.Contains(
		body,
		`data-month="2026-12" data-count="3"`,
	) {
		t.Error("monthly data missing")
	}

	if !strings.Contains(
		body,
		`href="/cars/1"`,
	) {
		t.Error("car link missing")
	}
}

func TestInformationRoutes(t *testing.T) {
	server := newServer(nil, nil)

	tests := []struct {
		method string
		path   string
		want   int
	}{
		{"GET", "/stats", 303},
		{"GET", "/about", 303},
		{"HEAD", "/stats", 303},
		{"HEAD", "/about", 303},
		{"POST", "/stats", 405},
		{"POST", "/about", 405},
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

				if w.Code != tt.want {
					t.Errorf(
						"status %d, want %d",
						w.Code,
						tt.want,
					)
				}
			},
		)
	}
}

func TestAboutPage(t *testing.T) {
	for _, role := range []string{
		models.RoleUser,
		models.RoleAdmin,
	} {
		t.Run(role, func(t *testing.T) {
			server := newServer(
				nil,
				&fakeHTTPAuth{
					session: fakeSession(role),
				},
			)

			r := httptest.NewRequest(
				http.MethodGet,
				"http://127.0.0.1:8080/about",
				nil,
			)

			r.AddCookie(&http.Cookie{
				Name:  sessionCookieName,
				Value: testToken(),
			})

			w := httptest.NewRecorder()

			server.Handler().ServeHTTP(w, r)

			if w.Code != http.StatusOK {
				t.Fatalf(
					"unexpected status %d",
					w.Code,
				)
			}

			body := w.Body.String()

			for _, expected := range []string{
				"Об авторе",
				"Радченко Антон Дмитриевич",
				"ТРПО24-1",
				"Финансовый университет",
				"Программная инженерия",
				"Эбрахим Али",
				"Контактные данные",
				"Дата начала разработки",
				"Дата завершения разработки",
				"Опыт работы с технологиями",
				"PostgreSQL",
				"245182@edu.fa.ru",
				"Октябрь 2026 г.",
				"Декабрь 2026 г.",
				`href="/stats"`,
				`href="/about"`,
			} {
				if !strings.Contains(
					body,
					expected,
				) {
					t.Errorf(
						"missing %q",
						expected,
					)
				}
			}

			if strings.Contains(
				body,
				testToken(),
			) {
				t.Error(
					"session token leaked",
				)
			}
		})
	}
}

func TestStatisticsMissingService(t *testing.T) {
	server := newServer(
		nil,
		&fakeHTTPAuth{
			session: fakeSession(models.RoleUser),
		},
	)

	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/stats",
		nil,
	)

	r.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: testToken(),
	})

	w := httptest.NewRecorder()

	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusInternalServerError {
		t.Errorf(
			"unexpected status %d",
			w.Code,
		)
	}
}
