package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"carsharing/internal/models"
	"carsharing/internal/services"
)

func testToken() string {
	return strings.Repeat("a", 64)
}

func testCSRFToken() string {
	return strings.Repeat("b", 64)
}

func successHandler() http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			w.WriteHeader(http.StatusNoContent)
		},
	)
}

func testFormRequest(
	method string,
	path string,
	token string,
) *http.Request {
	form := url.Values{
		"csrf_token": {token},
	}

	r := httptest.NewRequest(
		method,
		"http://127.0.0.1:8080"+path,
		strings.NewReader(form.Encode()),
	)

	r.Header.Set(
		"Content-Type",
		"application/x-www-form-urlencoded",
	)

	r.Header.Set(
		"Origin",
		"http://127.0.0.1:8080",
	)

	return r
}

func TestValidLocalHost(t *testing.T) {
	tests := []struct {
		host string
		want bool
	}{
		{"127.0.0.1", true},
		{"127.0.0.1:8080", true},
		{"127.0.0.1:18080", true},
		{"127.0.0.1:65535", true},
		{"127.0.0.1:0", false},
		{"127.0.0.1:65536", false},
		{"127.0.0.1:abc", false},
		{"127.0.0.1:+8080", false},
		{"127.0.0.1:08080", false},
		{"localhost:8080", false},
		{"example.com:8080", false},
		{"127.0.0.1.example.com", false},
		{"0.0.0.0:8080", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			if got := validLocalHost(tt.host); got != tt.want {
				t.Errorf(
					"got %v, want %v",
					got,
					tt.want,
				)
			}
		})
	}
}

func TestRequestSecurityHeaders(t *testing.T) {
	handler := requestSecurity(
		successHandler(),
	)

	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/",
		nil,
	)

	w := httptest.NewRecorder()

	handler.ServeHTTP(w, r)

	if w.Code != http.StatusNoContent {
		t.Fatalf(
			"unexpected status %d",
			w.Code,
		)
	}

	expected := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "same-origin",
		"Cache-Control":          "no-store",
	}

	for key, value := range expected {
		if w.Header().Get(key) != value {
			t.Errorf(
				"incorrect header %s",
				key,
			)
		}
	}

	csp := w.Header().Get(
		"Content-Security-Policy",
	)

	if !strings.Contains(
		csp,
		"frame-ancestors 'none'",
	) ||
		!strings.Contains(
			csp,
			"form-action 'self'",
		) {
		t.Error("missing CSP directives")
	}

	if strings.Contains(csp, "'unsafe-inline'") ||
		strings.Contains(csp, "'unsafe-eval'") {
		t.Error("unsafe CSP directive")
	}
}

func TestRequestSecurityRejectsHost(t *testing.T) {
	handler := requestSecurity(
		successHandler(),
	)

	r := httptest.NewRequest(
		http.MethodGet,
		"http://example.com/",
		nil,
	)

	r.Header.Set(
		"X-Forwarded-Host",
		"127.0.0.1:8080",
	)

	w := httptest.NewRecorder()

	handler.ServeHTTP(w, r)

	if w.Code != http.StatusBadRequest {
		t.Errorf(
			"unexpected status %d",
			w.Code,
		)
	}
}

func TestRequestBodyLimit(t *testing.T) {
	handler := requestSecurity(
		http.HandlerFunc(
			func(
				w http.ResponseWriter,
				r *http.Request,
			) {
				if !parseFormSafely(w, r) {
					return
				}

				w.WriteHeader(
					http.StatusNoContent,
				)
			},
		),
	)

	for _, unknownLength := range []bool{
		false,
		true,
	} {
		name := "known length"

		if unknownLength {
			name = "unknown length"
		}

		t.Run(name, func(t *testing.T) {
			body := "value=" +
				strings.Repeat(
					"a",
					maxRequestBody+1,
				)

			r := httptest.NewRequest(
				http.MethodPost,
				"http://127.0.0.1:8080/",
				strings.NewReader(body),
			)

			r.Header.Set(
				"Content-Type",
				"application/x-www-form-urlencoded",
			)

			if unknownLength {
				r.ContentLength = -1
			}

			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			if w.Code !=
				http.StatusRequestEntityTooLarge {
				t.Errorf(
					"unexpected status %d",
					w.Code,
				)
			}
		})
	}
}

type fakeAuthenticator struct {
	session *models.Session
	err     error
}

func (f fakeAuthenticator) Authenticate(
	ctx context.Context,
	token string,
) (*models.Session, error) {
	if token != testToken() {
		return nil, services.ErrUnauthorized
	}

	return f.session, f.err
}

func fakeSession(role string) *models.Session {
	return &models.Session{
		UserID:    42,
		CSRFToken: testCSRFToken(),
		User: models.User{
			ID:           42,
			FullName:     "Тестовый пользователь",
			Email:        "user@example.test",
			Role:         role,
			PasswordHash: "not-for-http-context",
		},
	}
}

func TestRequireAuth(t *testing.T) {
	tests := []struct {
		name      string
		method    string
		token     string
		session   *models.Session
		authError error
		want      int
	}{
		{
			"guest GET",
			http.MethodGet,
			"",
			nil,
			nil,
			http.StatusSeeOther,
		},
		{
			"guest POST",
			http.MethodPost,
			"",
			nil,
			nil,
			http.StatusUnauthorized,
		},
		{
			"invalid cookie",
			http.MethodGet,
			"invalid",
			nil,
			nil,
			http.StatusSeeOther,
		},
		{
			"expired session",
			http.MethodGet,
			testToken(),
			nil,
			services.ErrUnauthorized,
			http.StatusSeeOther,
		},
		{
			"database error",
			http.MethodGet,
			testToken(),
			nil,
			errors.New("private database error"),
			http.StatusInternalServerError,
		},
		{
			"valid user",
			http.MethodGet,
			testToken(),
			fakeSession(models.RoleUser),
			nil,
			http.StatusNoContent,
		},
		{
			"valid administrator",
			http.MethodGet,
			testToken(),
			fakeSession(models.RoleAdmin),
			nil,
			http.StatusNoContent,
		},
		{
			"unknown role",
			http.MethodGet,
			testToken(),
			fakeSession("UNKNOWN"),
			nil,
			http.StatusForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth := fakeAuthenticator{
				session: tt.session,
				err:     tt.authError,
			}

			handler := requireAuth(
				auth,
				http.HandlerFunc(
					func(
						w http.ResponseWriter,
						r *http.Request,
					) {
						identity, ok :=
							identityFromRequest(r)

						if !ok ||
							identity.UserID != 42 ||
							identity.Role !=
								tt.session.User.Role {
							t.Error(
								"invalid request identity",
							)
						}

						w.WriteHeader(
							http.StatusNoContent,
						)
					},
				),
			)

			r := httptest.NewRequest(
				tt.method,
				"http://127.0.0.1:8080/cars?actorID=999",
				nil,
			)

			if tt.token != "" {
				r.AddCookie(
					&http.Cookie{
						Name:  sessionCookieName,
						Value: tt.token,
					},
				)
			}

			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			if w.Code != tt.want {
				t.Errorf(
					"status %d, want %d",
					w.Code,
					tt.want,
				)
			}

			if tt.want == http.StatusSeeOther &&
				w.Header().Get("Location") != "/login" {
				t.Error(
					"unexpected login redirect",
				)
			}

			if strings.Contains(
				w.Body.String(),
				"private database error",
			) {
				t.Error(
					"private error leaked",
				)
			}

			if errors.Is(
				tt.authError,
				services.ErrUnauthorized,
			) {
				cookies := w.Result().Cookies()

				if len(cookies) != 1 ||
					cookies[0].MaxAge >= 0 {
					t.Error(
						"expired session cookie was not cleared",
					)
				}
			}
		})
	}
}

func TestRequireAdmin(t *testing.T) {
	for _, role := range []string{
		models.RoleUser,
		models.RoleAdmin,
	} {
		t.Run(role, func(t *testing.T) {
			handler := requireAuth(
				fakeAuthenticator{
					session: fakeSession(role),
				},
				requireAdmin(
					successHandler(),
				),
			)

			r := httptest.NewRequest(
				http.MethodGet,
				"http://127.0.0.1:8080/admin",
				nil,
			)

			r.AddCookie(
				&http.Cookie{
					Name:  sessionCookieName,
					Value: testToken(),
				},
			)

			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			want := http.StatusForbidden

			if role == models.RoleAdmin {
				want = http.StatusNoContent
			}

			if w.Code != want {
				t.Errorf(
					"status %d, want %d",
					w.Code,
					want,
				)
			}
		})
	}
}

func TestSessionCookie(t *testing.T) {
	for _, scheme := range []string{
		"http",
		"https",
	} {
		t.Run(scheme, func(t *testing.T) {
			r := httptest.NewRequest(
				http.MethodGet,
				scheme+"://127.0.0.1:8080/",
				nil,
			)

			w := httptest.NewRecorder()

			err := setSessionCookie(
				w,
				r,
				testToken(),
				time.Now().Add(time.Hour),
			)

			if err != nil {
				t.Fatal(err)
			}

			cookies := w.Result().Cookies()

			if len(cookies) != 1 {
				t.Fatal(
					"expected one session cookie",
				)
			}

			cookie := cookies[0]

			if cookie.Name != sessionCookieName ||
				cookie.Value != testToken() ||
				cookie.Path != "/" ||
				cookie.Domain != "" ||
				!cookie.HttpOnly ||
				cookie.Secure !=
					(scheme == "https") ||
				cookie.SameSite !=
					http.SameSiteStrictMode ||
				cookie.MaxAge <= 0 {
				t.Error(
					"incorrect cookie attributes",
				)
			}

			w = httptest.NewRecorder()

			clearSessionCookie(w, r)

			cookies = w.Result().Cookies()

			if len(cookies) != 1 ||
				cookies[0].Value != "" ||
				cookies[0].MaxAge >= 0 {
				t.Error(
					"session cookie was not cleared",
				)
			}
		})
	}
}

func TestDuplicateTokenCookies(t *testing.T) {
	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/",
		nil,
	)

	for i := 0; i < 2; i++ {
		r.AddCookie(
			&http.Cookie{
				Name:  sessionCookieName,
				Value: testToken(),
			},
		)
	}

	if _, ok := readTokenCookie(
		r,
		sessionCookieName,
	); ok {
		t.Error(
			"duplicate cookies were accepted",
		)
	}
}

func TestGuestCSRFToken(t *testing.T) {
	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/login",
		nil,
	)

	w := httptest.NewRecorder()

	token, err := guestCSRFToken(w, r)

	if err != nil {
		t.Fatal(err)
	}

	if !validHexToken(token) {
		t.Fatal(
			"invalid generated guest token",
		)
	}

	cookies := w.Result().Cookies()

	if len(cookies) != 1 ||
		cookies[0].Name != guestCookieName ||
		cookies[0].Value != token ||
		!cookies[0].HttpOnly ||
		cookies[0].SameSite !=
			http.SameSiteStrictMode {
		t.Fatal(
			"invalid guest cookie",
		)
	}

	r.AddCookie(cookies[0])

	w = httptest.NewRecorder()

	reused, err := guestCSRFToken(w, r)

	if err != nil || reused != token {
		t.Error(
			"guest token was not reused",
		)
	}

	if len(w.Result().Cookies()) != 0 {
		t.Error(
			"unexpected replacement guest cookie",
		)
	}
}

func TestGuestCSRFProtection(t *testing.T) {
	tests := []struct {
		name   string
		token  string
		cookie bool
		origin string
		want   int
	}{
		{
			"valid",
			testCSRFToken(),
			true,
			"http://127.0.0.1:8080",
			http.StatusNoContent,
		},
		{
			"missing cookie",
			testCSRFToken(),
			false,
			"http://127.0.0.1:8080",
			http.StatusForbidden,
		},
		{
			"missing token",
			"",
			true,
			"http://127.0.0.1:8080",
			http.StatusForbidden,
		},
		{
			"wrong token",
			testToken(),
			true,
			"http://127.0.0.1:8080",
			http.StatusForbidden,
		},
		{
			"foreign origin",
			testCSRFToken(),
			true,
			"http://example.com",
			http.StatusForbidden,
		},
		{
			"another port",
			testCSRFToken(),
			true,
			"http://127.0.0.1:9000",
			http.StatusForbidden,
		},
		{
			"missing origin",
			testCSRFToken(),
			true,
			"",
			http.StatusForbidden,
		},
	}

	handler := requestSecurity(
		requireGuestCSRF(
			successHandler(),
		),
	)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testFormRequest(
				http.MethodPost,
				"/login",
				tt.token,
			)

			if tt.origin == "" {
				r.Header.Del("Origin")
			} else {
				r.Header.Set(
					"Origin",
					tt.origin,
				)
			}

			if tt.cookie {
				r.AddCookie(
					&http.Cookie{
						Name:  guestCookieName,
						Value: testCSRFToken(),
					},
				)
			}

			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			if w.Code != tt.want {
				t.Errorf(
					"status %d, want %d",
					w.Code,
					tt.want,
				)
			}
		})
	}
}

func TestSessionCSRFProtection(t *testing.T) {
	tests := []struct {
		name  string
		token string
		want  int
	}{
		{
			"valid",
			testCSRFToken(),
			http.StatusNoContent,
		},
		{
			"missing",
			"",
			http.StatusForbidden,
		},
		{
			"incorrect",
			testToken(),
			http.StatusForbidden,
		},
	}

	handler := requestSecurity(
		requireAuth(
			fakeAuthenticator{
				session: fakeSession(
					models.RoleUser,
				),
			},
			requireSessionCSRF(
				successHandler(),
			),
		),
	)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testFormRequest(
				http.MethodPost,
				"/rentals/start",
				tt.token,
			)

			r.AddCookie(
				&http.Cookie{
					Name:  sessionCookieName,
					Value: testToken(),
				},
			)

			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			if w.Code != tt.want {
				t.Errorf(
					"status %d, want %d",
					w.Code,
					tt.want,
				)
			}
		})
	}
}

func TestCSRFFormRestrictions(t *testing.T) {
	handler := requestSecurity(
		requireGuestCSRF(
			successHandler(),
		),
	)

	tests := []struct {
		name        string
		contentType string
		body        string
		query       string
		want        int
	}{
		{
			"duplicate token",
			"application/x-www-form-urlencoded",
			"csrf_token=" + testCSRFToken() +
				"&csrf_token=" + testCSRFToken(),
			"",
			http.StatusForbidden,
		},
		{
			"query token only",
			"application/x-www-form-urlencoded",
			"other=value",
			"?csrf_token=" + testCSRFToken(),
			http.StatusForbidden,
		},
		{
			"unsupported content type",
			"application/json",
			"{}",
			"",
			http.StatusUnsupportedMediaType,
		},
		{
			"invalid form",
			"application/x-www-form-urlencoded",
			"value=%ZZ",
			"",
			http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(
				http.MethodPost,
				"http://127.0.0.1:8080/login"+
					tt.query,
				strings.NewReader(tt.body),
			)

			r.Header.Set(
				"Content-Type",
				tt.contentType,
			)

			r.Header.Set(
				"Origin",
				"http://127.0.0.1:8080",
			)

			r.AddCookie(
				&http.Cookie{
					Name:  guestCookieName,
					Value: testCSRFToken(),
				},
			)

			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			if w.Code != tt.want {
				t.Errorf(
					"status %d, want %d",
					w.Code,
					tt.want,
				)
			}
		})
	}
}

func TestSameOriginReferer(t *testing.T) {
	tests := []struct {
		referer string
		want    bool
	}{
		{
			"http://127.0.0.1:8080/login",
			true,
		},
		{
			"http://127.0.0.1:8080.example.com/",
			false,
		},
		{
			"http://127.0.0.1:9000/login",
			false,
		},
		{
			"https://127.0.0.1:8080/login",
			false,
		},
		{
			"",
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.referer, func(t *testing.T) {
			r := httptest.NewRequest(
				http.MethodPost,
				"http://127.0.0.1:8080/login",
				nil,
			)

			if tt.referer != "" {
				r.Header.Set(
					"Referer",
					tt.referer,
				)
			}

			if got := sameOrigin(r); got != tt.want {
				t.Errorf(
					"got %v, want %v",
					got,
					tt.want,
				)
			}
		})
	}
}

func TestAttemptLimiter(t *testing.T) {
	limiter := newAttemptLimiter(
		2,
		time.Minute,
		2,
	)

	now := time.Now()

	if !limiter.allow("client-a", now) ||
		!limiter.allow("client-a", now) {
		t.Fatal(
			"valid attempts rejected",
		)
	}

	if limiter.allow("client-a", now) {
		t.Error(
			"attempt limit was not enforced",
		)
	}

	if !limiter.allow("client-b", now) {
		t.Error(
			"independent client was rejected",
		)
	}

	if limiter.allow("client-c", now) {
		t.Error(
			"maximum key count was exceeded",
		)
	}

	later := now.Add(time.Minute)

	if !limiter.allow("client-c", later) {
		t.Error(
			"expired entries were not removed",
		)
	}

	if !limiter.allow("client-a", later) {
		t.Error(
			"expired attempt window was not reset",
		)
	}
}

func TestConcurrentAttemptLimiter(t *testing.T) {
	limiter := newAttemptLimiter(
		10,
		time.Minute,
		100,
	)

	var allowed atomic.Int64
	var wg sync.WaitGroup

	now := time.Now()

	for i := 0; i < 100; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			if limiter.allow(
				"same-client",
				now,
			) {
				allowed.Add(1)
			}
		}()
	}

	wg.Wait()

	if allowed.Load() != 10 {
		t.Errorf(
			"allowed %d attempts, want 10",
			allowed.Load(),
		)
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	handler := limitAttempts(
		newAttemptLimiter(
			1,
			time.Minute,
			10,
		),
		successHandler(),
	)

	for i := 0; i < 2; i++ {
		r := httptest.NewRequest(
			http.MethodPost,
			"http://127.0.0.1:8080/login",
			nil,
		)

		r.RemoteAddr = "127.0.0.1:12345"

		if i == 1 {
			r.Header.Set(
				"X-Forwarded-For",
				"192.0.2.10",
			)

			r.Header.Set(
				"X-Real-IP",
				"192.0.2.20",
			)
		}

		w := httptest.NewRecorder()

		handler.ServeHTTP(w, r)

		want := http.StatusNoContent

		if i == 1 {
			want = http.StatusTooManyRequests
		}

		if w.Code != want {
			t.Errorf(
				"status %d, want %d",
				w.Code,
				want,
			)
		}

		if i == 1 &&
			w.Header().Get("Retry-After") == "" {
			t.Error(
				"missing Retry-After header",
			)
		}
	}
}
