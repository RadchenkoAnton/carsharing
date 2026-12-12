package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"carsharing/internal/services"
)

func TestHome(t *testing.T) {
	server := New(&services.Services{})

	request := httptest.NewRequest(
		http.MethodGet,
		"/",
		nil,
	)

	request.Host = "127.0.0.1:8080"

	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(
		response,
		request,
	)

	if response.Code != http.StatusSeeOther {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusSeeOther,
		)
	}

	if response.Header().Get(
		"Location",
	) != "/login" {
		t.Error(
			"unexpected login redirect",
		)
	}

	if response.Header().Get(
		"Cache-Control",
	) != "no-store" {
		t.Error(
			"unexpected cache policy",
		)
	}
}

func TestHealth(t *testing.T) {
	server := New(&services.Services{})

	request := httptest.NewRequest(
		http.MethodGet,
		"/healthz",
		nil,
	)

	request.Host = "127.0.0.1:8080"

	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(
		response,
		request,
	)

	if response.Code != http.StatusOK {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusOK,
		)
	}

	if response.Body.String() != "OK\n" {
		t.Error("unexpected health response")
	}
}

func TestHTTPRoutes(t *testing.T) {
	server := New(&services.Services{})

	tests := []struct {
		name   string
		method string
		path   string
		status int
	}{
		{
			"home",
			http.MethodGet,
			"/",
			http.StatusSeeOther,
		},
		{
			"health",
			http.MethodGet,
			"/healthz",
			http.StatusOK,
		},
		{
			"unknown route",
			http.MethodGet,
			"/unknown",
			http.StatusNotFound,
		},
		{
			"login",
			http.MethodGet,
			"/login",
			http.StatusOK,
		},
		{
			"protected cars",
			http.MethodGet,
			"/cars",
			http.StatusSeeOther,
		},
		{
			"post home",
			http.MethodPost,
			"/",
			http.StatusMethodNotAllowed,
		},
		{
			"post health",
			http.MethodPost,
			"/healthz",
			http.StatusMethodNotAllowed,
		},
		{
			"delete home",
			http.MethodDelete,
			"/",
			http.StatusMethodNotAllowed,
		},
		{
			"head home",
			http.MethodHead,
			"/",
			http.StatusSeeOther,
		},
		{
			"head health",
			http.MethodHead,
			"/healthz",
			http.StatusOK,
		},
		{
			"registration page",
			http.MethodGet,
			"/register",
			http.StatusOK,
		},
		{
			"logout without session",
			http.MethodPost,
			"/logout",
			http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)

			request.Host = "127.0.0.1:8080"

			response := httptest.NewRecorder()

			server.Handler().ServeHTTP(
				response,
				request,
			)

			if response.Code != tt.status {
				t.Errorf(
					"status = %d, want %d",
					response.Code,
					tt.status,
				)
			}

			if tt.method == http.MethodHead &&
				response.Body.Len() != 0 {
				t.Error(
					"HEAD response must have no body",
				)
			}

			if tt.status ==
				http.StatusMethodNotAllowed {
				if !strings.Contains(
					response.Header().Get("Allow"),
					"GET",
				) {
					t.Error(
						"Allow header must include GET",
					)
				}
			}
		})
	}
}

func TestLocalAddress(t *testing.T) {
	tests := []struct {
		name  string
		port  string
		want  string
		valid bool
	}{
		{
			"default port",
			"8080",
			"127.0.0.1:8080",
			true,
		},
		{
			"alternative port",
			"18080",
			"127.0.0.1:18080",
			true,
		},
		{
			"minimum port",
			"1",
			"127.0.0.1:1",
			true,
		},
		{
			"maximum port",
			"65535",
			"127.0.0.1:65535",
			true,
		},
		{
			"zero",
			"0",
			"",
			false,
		},
		{
			"negative",
			"-1",
			"",
			false,
		},
		{
			"too large",
			"65536",
			"",
			false,
		},
		{
			"empty",
			"",
			"",
			false,
		},
		{
			"invalid",
			"abc",
			"",
			false,
		},
		{
			"external address",
			"0.0.0.0:8080",
			"",
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address, err := localAddress(tt.port)

			if tt.valid {
				if err != nil {
					t.Fatal(err)
				}

				if address != tt.want {
					t.Errorf(
						"address = %q, want %q",
						address,
						tt.want,
					)
				}

				return
			}

			if err == nil {
				t.Error(
					"invalid port was accepted",
				)
			}
		})
	}
}

func TestRunInvalidPort(t *testing.T) {
	server := New(&services.Services{})

	err := server.Run(
		context.Background(),
		"invalid",
	)

	if err == nil {
		t.Error("expected invalid port error")
	}
}

func TestRunCancelledContext(t *testing.T) {
	server := New(&services.Services{})

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	err := server.Run(ctx, "8080")

	if !errors.Is(err, context.Canceled) {
		t.Errorf(
			"expected context.Canceled, got %v",
			err,
		)
	}
}
