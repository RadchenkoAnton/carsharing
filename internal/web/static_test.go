package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestStylesheetRoute(t *testing.T) {
	server := newServer(nil, nil)

	for _, method := range []string{
		http.MethodGet,
		http.MethodHead,
	} {
		t.Run(method, func(t *testing.T) {
			r := httptest.NewRequest(
				method,
				"http://127.0.0.1:8080/static/app.css",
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
				"text/css; charset=utf-8" {
				t.Error("incorrect CSS content type")
			}

			if w.Header().Get("Content-Length") !=
				strconv.Itoa(len(appStylesheet)) {
				t.Error("incorrect content length")
			}

			if w.Header().Get("X-Content-Type-Options") !=
				"nosniff" {
				t.Error("missing security header")
			}

			if w.Header().Get("Cache-Control") !=
				"no-store" {
				t.Error("incorrect cache policy")
			}

			if method == http.MethodHead {
				if w.Body.Len() != 0 {
					t.Error("HEAD returned a body")
				}
			} else {
				if !bytes.Equal(
					w.Body.Bytes(),
					appStylesheet,
				) {
					t.Error("stylesheet body differs")
				}
			}
		})
	}
}

func TestStaticRouteRestrictions(t *testing.T) {
	server := newServer(nil, nil)

	tests := []struct {
		method string
		path   string
		host   string
		want   int
	}{
		{
			"POST",
			"/static/app.css",
			"127.0.0.1:8080",
			405,
		},
		{
			"GET",
			"/static",
			"127.0.0.1:8080",
			404,
		},
		{
			"GET",
			"/static/",
			"127.0.0.1:8080",
			404,
		},
		{
			"GET",
			"/static/main.go",
			"127.0.0.1:8080",
			404,
		},
		{
			"GET",
			"/static/go.mod",
			"127.0.0.1:8080",
			404,
		},
		{
			"GET",
			"/static/.env",
			"127.0.0.1:8080",
			404,
		},
		{
			"GET",
			"/static/templates/auth.html",
			"127.0.0.1:8080",
			404,
		},
		{
			"GET",
			"/static/app.css",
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

func TestAuthPagesLoadStylesheet(t *testing.T) {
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
					"status %d, want 200",
					w.Code,
				)
			}

			body := w.Body.String()

			if strings.Count(
				body,
				`href="/static/app.css"`,
			) != 1 {
				t.Error(
					"expected exactly one stylesheet",
				)
			}

			if !strings.Contains(
				body,
				`class="auth-page"`,
			) {
				t.Error("auth body class missing")
			}

			if !strings.Contains(
				body,
				`class="auth-main"`,
			) {
				t.Error("auth layout class missing")
			}

			if strings.Contains(
				body,
				" style=",
			) {
				t.Error("inline style found")
			}
		})
	}
}

func TestEmbeddedDesignSystem(t *testing.T) {
	if len(appStylesheet) == 0 {
		t.Fatal("stylesheet is empty")
	}

	css := string(appStylesheet)

	for _, expected := range []string{
		":root",
		"#172033",
		"#2563eb",
		"#f4f6fa",
		".app-header",
		".auth-main",
		".home-grid",
		".filter-form",
		".table-wrap",
		".status-badge",
		".button-danger",
		"@media (max-width: 640px)",
		"prefers-reduced-motion",
		":focus-visible",
	} {
		if !strings.Contains(css, expected) {
			t.Errorf(
				"missing CSS element %q",
				expected,
			)
		}
	}

	for _, prohibited := range []string{
		"@import",
		"http://",
		"https://",
	} {
		if strings.Contains(css, prohibited) {
			t.Errorf(
				"unexpected external resource %q",
				prohibited,
			)
		}
	}
}
