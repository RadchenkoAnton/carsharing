package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"carsharing/internal/models"
	"carsharing/internal/repositories"
)

func TestJavaScriptRoute(t *testing.T) {
	server := newServer(nil, nil)

	for _, method := range []string{
		http.MethodGet,
		http.MethodHead,
	} {
		t.Run(method, func(t *testing.T) {
			r := httptest.NewRequest(
				method,
				"http://127.0.0.1:8080/static/app.js",
				nil,
			)

			w := httptest.NewRecorder()

			server.Handler().ServeHTTP(w, r)

			if w.Code != http.StatusOK {
				t.Fatalf(
					"status %d, want 200",
					w.Code,
				)
			}

			if w.Header().Get("Content-Type") !=
				"text/javascript; charset=utf-8" {
				t.Error("incorrect JavaScript type")
			}

			if w.Header().Get("Content-Length") !=
				strconv.Itoa(len(appJavaScript)) {
				t.Error("incorrect content length")
			}

			if w.Header().Get("X-Content-Type-Options") !=
				"nosniff" {
				t.Error("missing nosniff")
			}

			if method == http.MethodHead {
				if w.Body.Len() != 0 {
					t.Error("HEAD returned body")
				}
			} else {
				if !bytes.Equal(
					w.Body.Bytes(),
					appJavaScript,
				) {
					t.Error("incorrect script body")
				}
			}
		})
	}
}

func TestJavaScriptRestrictions(t *testing.T) {
	server := newServer(nil, nil)

	tests := []struct {
		method string
		path   string
		host   string
		want   int
	}{
		{
			"POST",
			"/static/app.js",
			"127.0.0.1:8080",
			405,
		},
		{
			"GET",
			"/static/unknown.js",
			"127.0.0.1:8080",
			404,
		},
		{
			"GET",
			"/static/app.js",
			"example.com",
			400,
		},
	}

	for _, tt := range tests {
		t.Run(
			tt.method+" "+tt.path+" "+tt.host,
			func(t *testing.T) {
				r := httptest.NewRequest(
					tt.method,
					"http://"+tt.host+tt.path,
					nil,
				)

				w := httptest.NewRecorder()

				server.Handler().ServeHTTP(w, r)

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

func TestAuthPagesLoadJavaScript(t *testing.T) {
	server := newServer(nil, nil)

	for _, path := range []string{
		"/login",
		"/register",
	} {
		t.Run(path, func(t *testing.T) {
			r := httptest.NewRequest(
				http.MethodGet,
				"http://127.0.0.1:8080"+path,
				nil,
			)

			w := httptest.NewRecorder()

			server.Handler().ServeHTTP(w, r)

			if w.Code != http.StatusOK {
				t.Fatalf(
					"unexpected status %d",
					w.Code,
				)
			}

			body := w.Body.String()

			if strings.Count(
				body,
				`src="/static/app.js"`,
			) != 1 {
				t.Error(
					"expected exactly one script",
				)
			}

			if !strings.Contains(
				body,
				`src="/static/app.js" defer`,
			) {
				t.Error("defer missing")
			}
		})
	}
}

func TestRentalTimerTemplate(t *testing.T) {
	started := time.Date(
		2026, 12, 11,
		10, 0, 0, 0,
		time.UTC,
	)

	ended := started.Add(
		2 * time.Minute,
	)

	for _, tt := range []struct {
		name      string
		admin     bool
		completed bool
		wantTimer bool
	}{
		{
			"active client",
			false, false, true,
		},
		{
			"completed client",
			false, true, false,
		},
		{
			"active administrator",
			true, false, false,
		},
		{
			"completed administrator",
			true, true, false,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rental := &models.Rental{
				ID:             1,
				CarID:          1,
				StartedAt:      started,
				PricePerMinute: 1234,
				Car: models.Car{
					ID:    1,
					Brand: "Kia",
					Model: "Rio",
				},
			}

			if tt.completed {
				rental.EndedAt = &ended
				rental.TotalCost = 2468
			}

			data := catalogPageData{
				Identity: requestIdentity{
					UserID: 42,
				},

				CSRFToken: testCSRFToken(),

				IsAdmin: tt.admin,
				Rental:  rental,

				ServerTimeMillis: started.
					Add(30 * time.Second).
					UnixMilli(),
			}

			r := httptest.NewRequest(
				http.MethodGet,
				"http://127.0.0.1:8080/rentals/1",
				nil,
			)

			w := httptest.NewRecorder()

			renderAuthPage(
				w, r,
				"rental",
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

			hasTimer := strings.Contains(
				body,
				"data-rental-timer",
			)

			if hasTimer != tt.wantTimer {
				t.Error(
					"incorrect timer visibility",
				)
			}

			if tt.wantTimer {
				if !strings.Contains(
					body,
					`data-price-kopecks="1234"`,
				) {
					t.Error(
						"incorrect historical rate",
					)
				}

				if !strings.Contains(
					body,
					"data-started-ms=",
				) {
					t.Error(
						"missing start timestamp",
					)
				}
			}
		})
	}
}

func TestCatalogReferenceFilters(t *testing.T) {
	data := catalogPageData{
		Filter: url.Values{
			"zone_id":   {"2"},
			"tariff_id": {"3"},
		},

		Page: repositories.PageInfo{
			Number:     1,
			Size:       20,
			TotalPages: 1,
		},

		FilterZones: []models.Zone{
			{
				ID:   2,
				Name: "Тестовая зона",
			},
		},

		FilterTariffs: []models.Tariff{
			{
				ID:             3,
				Name:           "Тестовый тариф",
				PricePerMinute: 1234,
			},
		},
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

	for _, value := range []string{
		`<select name="zone_id"`,
		`<select name="tariff_id"`,
		"Тестовая зона",
		"Тестовый тариф",
		"12,34",
	} {
		if !strings.Contains(body, value) {
			t.Errorf(
				"missing %q",
				value,
			)
		}
	}
}

func TestInteractiveScriptSafety(t *testing.T) {
	if len(appJavaScript) == 0 {
		t.Fatal("JavaScript is empty")
	}

	script := string(appJavaScript)

	for _, prohibited := range []string{
		"innerHTML",
		"outerHTML",
		"document.write",
		"eval(",
		"new Function(",
		"localStorage",
		"sessionStorage",
		"document.cookie",
		"fetch(",
		"XMLHttpRequest",
	} {
		if strings.Contains(
			script,
			prohibited,
		) {
			t.Errorf(
				"unexpected JavaScript operation %q",
				prohibited,
			)
		}
	}

	for _, expected := range []string{
		"setupNavigation",
		"setupConfirmations",
		"setupPasswordVisibility",
		"setupMonthlyChart",
		"setupPopularChart",
		"setupRentalTimers",
		"createElementNS",
		"textContent",
		"performance.now()",
		"BigInt",
	} {
		if !strings.Contains(
			script,
			expected,
		) {
			t.Errorf(
				"missing script element %q",
				expected,
			)
		}
	}
}

func TestForbiddenPageForClient(t *testing.T) {
	server := newServer(
		nil,
		&fakeHTTPAuth{
			session: fakeSession(models.RoleUser),
		},
	)

	t.Run("protected page", func(t *testing.T) {
		r := httptest.NewRequest(
			http.MethodGet,
			"http://127.0.0.1:8080/admin/users",
			nil,
		)

		r.AddCookie(&http.Cookie{
			Name:  sessionCookieName,
			Value: testToken(),
		})

		w := httptest.NewRecorder()

		server.Handler().ServeHTTP(w, r)

		assertForbiddenPage(t, w)
	})

	t.Run("protected operation", func(t *testing.T) {
		r := authFormRequest(
			"/admin/users/1/role",
			url.Values{
				"csrf_token": {testCSRFToken()},
				"role":       {"ADMIN"},
			},
			sessionCookieName,
			testToken(),
		)

		w := httptest.NewRecorder()

		server.Handler().ServeHTTP(w, r)

		assertForbiddenPage(t, w)
	})
}

func assertForbiddenPage(
	t *testing.T,
	w *httptest.ResponseRecorder,
) {
	t.Helper()

	if w.Code != http.StatusForbidden {
		t.Fatalf(
			"status %d, want 403",
			w.Code,
		)
	}

	if !strings.HasPrefix(
		w.Header().Get("Content-Type"),
		"text/html",
	) {
		t.Error("expected HTML error page")
	}

	body := w.Body.String()

	for _, expected := range []string{
		"Недостаточно прав доступа",
		`role="alert"`,
		`href="/static/app.css"`,
		`src="/static/app.js"`,
		`href="/"`,
		`class="app-header"`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("missing %q", expected)
		}
	}

	if strings.Contains(
		body,
		`href="/admin/users"`,
	) {
		t.Error(
			"administrative link exposed to client",
		)
	}

	if strings.Contains(body, testToken()) {
		t.Error("session token exposed")
	}
}
