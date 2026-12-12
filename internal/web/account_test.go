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

func TestPasswordFormParsing(t *testing.T) {
	r := httptest.NewRequest(
		http.MethodPost,
		"http://127.0.0.1:8080/profile/password",
		nil,
	)

	r.PostForm = url.Values{
		"current_password": {"OldPassword123!"},
		"new_password":     {"NewPassword123!"},
		"new_password_confirmation": {
			"NewPassword123!",
		},
		"actorID": {"999"},
	}

	form, err := readPasswordForm(r)
	if err != nil {
		t.Fatal(err)
	}

	if form.CurrentPassword != "OldPassword123!" ||
		form.NewPassword != "NewPassword123!" ||
		form.Confirmation != "NewPassword123!" {
		t.Error("incorrect password form")
	}

	r.PostForm.Add(
		"new_password",
		"duplicate",
	)

	if _, err := readPasswordForm(r); err == nil {
		t.Error("duplicate password accepted")
	}

	r.PostForm.Set(
		"new_password",
		"NewPassword123!",
	)

	r.PostForm.Del(
		"new_password_confirmation",
	)

	if _, err := readPasswordForm(r); err == nil {
		t.Error("missing confirmation accepted")
	}
}

func TestAccountRoutesRequireAuth(t *testing.T) {
	server := newServer(nil, nil)

	tests := []struct {
		method string
		path   string
		want   int
	}{
		{"GET", "/profile", 303},
		{"POST", "/profile", 401},
		{"POST", "/profile/password", 401},
		{"GET", "/admin/users", 303},
		{"POST", "/admin/users/1/role", 401},
		{"GET", "/profile/password", 405},
		{"GET", "/admin/users/1/role", 405},
	}

	for _, tt := range tests {
		t.Run(
			tt.method+" "+tt.path,
			func(t *testing.T) {
				r := httptest.NewRequest(
					tt.method,
					"http://127.0.0.1:8080"+tt.path,
					nil,
				)

				w := httptest.NewRecorder()

				server.Handler().
					ServeHTTP(w, r)

				if w.Code != tt.want {
					t.Errorf(
						"status %d, want %d",
						w.Code, tt.want,
					)
				}
			},
		)
	}
}

func TestUserCannotManageAccounts(t *testing.T) {
	server := newServer(
		nil,
		&fakeHTTPAuth{
			session: fakeSession(models.RoleUser),
		},
	)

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

	if w.Code != http.StatusForbidden {
		t.Errorf("unexpected status %d", w.Code)
	}

	r = authFormRequest(
		"/admin/users/1/role",
		url.Values{
			"csrf_token": {testCSRFToken()},
			"role":       {"ADMIN"},
		},
		sessionCookieName,
		testToken(),
	)

	w = httptest.NewRecorder()

	server.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusForbidden {
		t.Errorf("unexpected status %d", w.Code)
	}
}

func TestAccountRoutesRequireCSRF(t *testing.T) {
	tests := []struct {
		role string
		path string
	}{
		{models.RoleUser, "/profile"},
		{models.RoleUser, "/profile/password"},
		{models.RoleAdmin, "/profile"},
		{models.RoleAdmin, "/profile/password"},
		{models.RoleAdmin, "/admin/users/1/role"},
	}

	for _, tt := range tests {
		t.Run(
			tt.role+" "+tt.path,
			func(t *testing.T) {
				server := newServer(
					nil,
					&fakeHTTPAuth{
						session: fakeSession(tt.role),
					},
				)

				r := authFormRequest(
					tt.path,
					url.Values{
						"csrf_token": {"incorrect"},
					},
					sessionCookieName,
					testToken(),
				)

				w := httptest.NewRecorder()

				server.Handler().
					ServeHTTP(w, r)

				if w.Code != http.StatusForbidden {
					t.Errorf(
						"status %d, want 403",
						w.Code,
					)
				}
			},
		)
	}
}

func TestProfileTemplate(t *testing.T) {
	data := accountPageData{
		catalogPageData: catalogPageData{
			Identity: requestIdentity{
				UserID:   42,
				FullName: "Тестовый клиент",
				Role:     models.RoleUser,
			},
			CSRFToken: testCSRFToken(),
		},
		Profile: &models.User{
			ID:           42,
			Role:         models.RoleUser,
			PasswordHash: "secret-hash-marker",
		},
		FullName: "<script>alert(1)</script>",
		Email:    "test@example.test",

		PasswordFields: map[string]string{
			"new_password_confirmation": "Новые пароли не совпадают",
		},
	}

	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/profile",
		nil,
	)

	w := httptest.NewRecorder()

	renderAuthPage(
		w, r,
		"profile",
		http.StatusOK,
		data,
	)

	if w.Code != http.StatusOK {
		t.Fatalf("template status %d", w.Code)
	}

	body := w.Body.String()

	for _, expected := range []string{
		"Личный кабинет",
		`action="/profile"`,
		`action="/profile/password"`,
		"&lt;script&gt;",
		"Новые пароли не совпадают",
		"test@example.test",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("missing %q", expected)
		}
	}

	if strings.Contains(body, "<script>") ||
		strings.Contains(body, "secret-hash-marker") {
		t.Error("unsafe profile rendering")
	}
}

func TestAdminUsersTemplate(t *testing.T) {
	data := accountPageData{
		catalogPageData: catalogPageData{
			Identity: requestIdentity{
				UserID:   1,
				FullName: "Администратор",
				Role:     models.RoleAdmin,
			},
			IsAdmin:     true,
			CSRFToken:   testCSRFToken(),
			Filter:      make(url.Values),
			SortOptions: userSortOptions,
			Page: repositories.PageInfo{
				Number:     1,
				Size:       20,
				Total:      2,
				TotalPages: 1,
			},
		},
		Users: []models.User{
			{
				ID:           1,
				FullName:     "Администратор",
				Role:         models.RoleAdmin,
				PasswordHash: "admin-hash-marker",
			},
			{
				ID:           2,
				FullName:     "<script>alert(1)</script>",
				Role:         models.RoleUser,
				PasswordHash: "user-hash-marker",
			},
		},
	}

	r := httptest.NewRequest(
		http.MethodGet,
		"http://127.0.0.1:8080/admin/users",
		nil,
	)

	w := httptest.NewRecorder()

	renderAuthPage(
		w, r,
		"admin-users",
		http.StatusOK,
		data,
	)

	if w.Code != http.StatusOK {
		t.Fatalf("template status %d", w.Code)
	}

	body := w.Body.String()

	if !strings.Contains(
		body,
		`action="/admin/users/2/role"`,
	) {
		t.Error("role management form missing")
	}

	if strings.Contains(
		body,
		`action="/admin/users/1/role"`,
	) {
		t.Error("administrator can edit own role in UI")
	}

	if !strings.Contains(
		body,
		"Ваша учётная запись",
	) {
		t.Error("own account indicator missing")
	}

	if strings.Contains(body, "<script>") ||
		strings.Contains(body, "admin-hash-marker") ||
		strings.Contains(body, "user-hash-marker") {
		t.Error("unsafe user list rendering")
	}
}
