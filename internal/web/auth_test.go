package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"carsharing/internal/models"
	"carsharing/internal/services"
)

type fakeHTTPAuth struct {
	session *models.Session

	registerInput services.RegistrationInput
	registerCalls int

	loginEmail    string
	loginPassword string
	loginCalls    int

	logoutTokens []string

	loginError error
}

func (f *fakeHTTPAuth) Authenticate(
	ctx context.Context,
	token string,
) (*models.Session, error) {
	if token != testToken() ||
		f.session == nil {
		return nil, services.ErrUnauthorized
	}

	return f.session, nil
}

func (f *fakeHTTPAuth) Register(
	ctx context.Context,
	input services.RegistrationInput,
) (*models.User, error) {
	f.registerCalls++
	f.registerInput = input

	return &models.User{
		ID:       42,
		FullName: input.FullName,
		Email:    input.Email,
		Role:     models.RoleUser,
	}, nil
}

func (f *fakeHTTPAuth) Login(
	ctx context.Context,
	email string,
	password string,
) (*services.LoginResult, error) {
	f.loginCalls++
	f.loginEmail = email
	f.loginPassword = password

	if f.loginError != nil {
		return nil, f.loginError
	}

	return &services.LoginResult{
		Token:     testToken(),
		CSRFToken: testCSRFToken(),
		ExpiresAt: time.Now().Add(time.Hour),
	}, nil
}

func (f *fakeHTTPAuth) Logout(
	ctx context.Context,
	token string,
) error {
	f.logoutTokens = append(
		f.logoutTokens,
		token,
	)

	return nil
}

func authFormRequest(
	path string,
	fields url.Values,
	cookieName string,
	cookieToken string,
) *http.Request {
	r := httptest.NewRequest(
		http.MethodPost,
		"http://127.0.0.1:8080"+path,
		strings.NewReader(fields.Encode()),
	)

	r.Header.Set(
		"Content-Type",
		"application/x-www-form-urlencoded",
	)

	r.Header.Set(
		"Origin",
		"http://127.0.0.1:8080",
	)

	r.AddCookie(
		&http.Cookie{
			Name:  cookieName,
			Value: cookieToken,
		},
	)

	return r
}

func TestAuthPages(t *testing.T) {
	server := New(&services.Services{})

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

			if w.Header().Get(
				"Content-Type",
			) != "text/html; charset=utf-8" {
				t.Error(
					"unexpected content type",
				)
			}

			body := w.Body.String()

			if !strings.Contains(
				body,
				`name="csrf_token"`,
			) {
				t.Error(
					"missing CSRF form field",
				)
			}

			cookies := w.Result().Cookies()

			if len(cookies) != 1 ||
				cookies[0].Name != guestCookieName ||
				!validHexToken(cookies[0].Value) {
				t.Fatal(
					"missing guest CSRF cookie",
				)
			}

			if !strings.Contains(
				body,
				cookies[0].Value,
			) {
				t.Error(
					"form and cookie tokens differ",
				)
			}
		})
	}
}

func TestRegisterHandler(t *testing.T) {
	auth := &fakeHTTPAuth{}
	server := newServer(nil, auth)

	fields := url.Values{
		"csrf_token":            {testCSRFToken()},
		"full_name":             {"Тестовый клиент"},
		"email":                 {"user@example.test"},
		"password":              {"TestPassword123!"},
		"password_confirmation": {"different"},
		"role":                  {"ADMIN"},
	}

	r := authFormRequest(
		"/register",
		fields,
		guestCookieName,
		testCSRFToken(),
	)

	w := httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusUnprocessableEntity ||
		auth.registerCalls != 0 {
		t.Fatal(
			"password mismatch was accepted",
		)
	}

	if strings.Contains(
		w.Body.String(),
		"TestPassword123!",
	) {
		t.Error(
			"password was rendered in HTML",
		)
	}

	fields.Set(
		"password_confirmation",
		"TestPassword123!",
	)

	r = authFormRequest(
		"/register",
		fields,
		guestCookieName,
		testCSRFToken(),
	)

	w = httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusSeeOther ||
		w.Header().Get("Location") !=
			"/login?registered=1" ||
		auth.registerCalls != 1 {
		t.Fatal(
			"registration did not complete",
		)
	}

	if auth.registerInput.Email !=
		"user@example.test" {
		t.Error(
			"incorrect registration input",
		)
	}
}

func TestLoginHandler(t *testing.T) {
	auth := &fakeHTTPAuth{
		loginError: services.ErrInvalidCredentials,
	}

	server := newServer(nil, auth)

	fields := url.Values{
		"csrf_token": {testCSRFToken()},
		"email":      {"user@example.test"},
		"password":   {"TestPassword123!"},
	}

	r := authFormRequest(
		"/login",
		fields,
		guestCookieName,
		testCSRFToken(),
	)

	w := httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusUnauthorized {
		t.Fatal(
			"invalid credentials were accepted",
		)
	}

	if strings.Contains(
		w.Body.String(),
		"TestPassword123!",
	) {
		t.Error(
			"password was rendered in HTML",
		)
	}

	auth.loginError = nil

	r = authFormRequest(
		"/login",
		fields,
		guestCookieName,
		testCSRFToken(),
	)

	w = httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusSeeOther ||
		w.Header().Get("Location") != "/" {
		t.Fatal(
			"successful login did not redirect",
		)
	}

	found := false

	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			found = cookie.Value == testToken() &&
				cookie.HttpOnly &&
				cookie.SameSite ==
					http.SameSiteStrictMode
		}
	}

	if !found {
		t.Error(
			"session cookie was not set",
		)
	}
}

func TestProtectedHomeEscaping(t *testing.T) {
	session := fakeSession(models.RoleUser)

	session.User.FullName =
		"<script>alert(1)</script>"

	auth := &fakeHTTPAuth{
		session: session,
	}

	server := newServer(nil, auth)

	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/",
		nil,
	)

	r.AddCookie(
		&http.Cookie{
			Name:  sessionCookieName,
			Value: testToken(),
		},
	)

	w := httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatal(
			"authorized home was rejected",
		)
	}

	body := w.Body.String()

	if strings.Contains(
		body,
		"<script>",
	) {
		t.Error(
			"user input was not escaped",
		)
	}

	if !strings.Contains(
		body,
		"&lt;script&gt;",
	) {
		t.Error(
			"escaped name is missing",
		)
	}

	if strings.Contains(
		body,
		session.User.PasswordHash,
	) {
		t.Error(
			"password hash leaked",
		)
	}

	if strings.Contains(
		body,
		testToken(),
	) {
		t.Error(
			"session token leaked into HTML",
		)
	}
}

func TestLogoutHandler(t *testing.T) {
	auth := &fakeHTTPAuth{
		session: fakeSession(models.RoleUser),
	}

	server := newServer(nil, auth)

	fields := url.Values{
		"csrf_token": {"incorrect"},
	}

	r := authFormRequest(
		"/logout",
		fields,
		sessionCookieName,
		testToken(),
	)

	w := httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusForbidden ||
		len(auth.logoutTokens) != 0 {
		t.Fatal(
			"logout without valid CSRF was accepted",
		)
	}

	fields.Set(
		"csrf_token",
		testCSRFToken(),
	)

	r = authFormRequest(
		"/logout",
		fields,
		sessionCookieName,
		testToken(),
	)

	w = httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusSeeOther ||
		w.Header().Get("Location") != "/login" ||
		len(auth.logoutTokens) != 1 ||
		auth.logoutTokens[0] != testToken() {
		t.Fatal(
			"logout did not revoke session",
		)
	}

	found := false

	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == sessionCookieName &&
			cookie.MaxAge < 0 {
			found = true
		}
	}

	if !found {
		t.Error(
			"session cookie was not cleared",
		)
	}
}

func TestDuplicatePostField(t *testing.T) {
	r := httptest.NewRequest(
		http.MethodPost,
		"http://127.0.0.1:8080/login",
		nil,
	)

	r.PostForm = url.Values{
		"email": {
			"first@example.test",
			"second@example.test",
		},
	}

	if _, ok := postField(r, "email"); ok {
		t.Error(
			"duplicate field was accepted",
		)
	}

	if _, ok := postField(r, "password"); ok {
		t.Error(
			"missing field was accepted",
		)
	}
}
