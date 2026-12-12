package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"html/template"
	"net/http"

	"carsharing/internal/models"
	"carsharing/internal/services"
)

//go:embed templates/*.html
var authTemplateFiles embed.FS

var authTemplates = template.Must(
	template.New("auth").
		Funcs(template.FuncMap{
			"money":     formatMoney,
			"dateTime":  formatTime,
			"endTime":   formatEnd,
			"carStatus": carStatusLabel,
		}).
		ParseFS(
			authTemplateFiles,
			"templates/*.html",
		),
)

// authHTTPService описывает операции авторизации,
// необходимые HTTP-обработчикам.
type authHTTPService interface {
	sessionAuthenticator

	Register(
		ctx context.Context,
		input services.RegistrationInput,
	) (*models.User, error)

	Login(
		ctx context.Context,
		email string,
		password string,
	) (*services.LoginResult, error)

	Logout(
		ctx context.Context,
		token string,
	) error
}

// authPageData содержит данные HTML-страниц.
// Пароли и токены сессий в шаблоны не передаются.
type authPageData struct {
	FullName   string
	Email      string
	CSRFToken  string
	Error      string
	Fields     map[string]string
	Registered bool
	Identity   requestIdentity
	IsAdmin    bool
}

// internalError возвращает безопасное сообщение
// без раскрытия ошибок PostgreSQL.
func internalError(w http.ResponseWriter) {
	http.Error(
		w,
		"Внутренняя ошибка сервера",
		http.StatusInternalServerError,
	)
}

// renderAuthPage предварительно формирует HTML
// в памяти и только затем отправляет ответ.
func renderAuthPage(
	w http.ResponseWriter,
	r *http.Request,
	name string,
	status int,
	data any,
) {
	var buffer bytes.Buffer

	if err := authTemplates.ExecuteTemplate(
		&buffer,
		name,
		data,
	); err != nil {
		internalError(w)
		return
	}

	w.Header().Set(
		"Content-Type",
		"text/html; charset=utf-8",
	)

	w.Header().Set(
		"Cache-Control",
		"no-store",
	)

	w.WriteHeader(status)

	if r.Method != http.MethodHead {
		_, _ = w.Write(buffer.Bytes())
	}
}

// postField принимает единственное значение
// поля из тела POST-формы, но не из URL.
func postField(
	r *http.Request,
	name string,
) (string, bool) {
	values := r.PostForm[name]

	if len(values) != 1 {
		return "", false
	}

	return values[0], true
}

func (s *Server) loginPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	token, err := guestCSRFToken(w, r)

	if err != nil {
		internalError(w)
		return
	}

	renderAuthPage(
		w,
		r,
		"login",
		http.StatusOK,
		authPageData{
			CSRFToken: token,
			Registered: r.URL.Query().
				Get("registered") == "1",
		},
	)
}

func (s *Server) registerPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	token, err := guestCSRFToken(w, r)

	if err != nil {
		internalError(w)
		return
	}

	renderAuthPage(
		w,
		r,
		"register",
		http.StatusOK,
		authPageData{
			CSRFToken: token,
		},
	)
}

// register обрабатывает защищённую гостевым
// CSRF-токеном форму регистрации.
func (s *Server) register(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.auth == nil {
		internalError(w)
		return
	}

	fullName, nameOK := postField(
		r, "full_name",
	)

	email, emailOK := postField(
		r, "email",
	)

	password, passwordOK := postField(
		r, "password",
	)

	confirmation, confirmationOK := postField(
		r, "password_confirmation",
	)

	if !nameOK ||
		!emailOK ||
		!passwordOK ||
		!confirmationOK {
		http.Error(
			w,
			"Некорректные данные формы",
			http.StatusBadRequest,
		)

		return
	}

	token, ok := readTokenCookie(
		r,
		guestCookieName,
	)

	if !ok {
		http.Error(
			w,
			"Запрос отклонён проверкой CSRF",
			http.StatusForbidden,
		)

		return
	}

	data := authPageData{
		FullName:  fullName,
		Email:     email,
		CSRFToken: token,
	}

	if password != confirmation {
		data.Error =
			"Проверьте правильность заполнения полей"

		data.Fields = map[string]string{
			"password_confirmation": "Пароли не совпадают",
		}

		renderAuthPage(
			w,
			r,
			"register",
			http.StatusUnprocessableEntity,
			data,
		)

		return
	}

	_, err := s.auth.Register(
		r.Context(),
		services.RegistrationInput{
			FullName: fullName,
			Email:    email,
			Password: password,
		},
	)

	if err != nil {
		var validation *services.ValidationError

		if errors.As(err, &validation) {
			data.Error =
				"Проверьте правильность заполнения полей"

			data.Fields = validation.Fields

			renderAuthPage(
				w,
				r,
				"register",
				http.StatusUnprocessableEntity,
				data,
			)

			return
		}

		internalError(w)
		return
	}

	clearGuestCookie(w, r)

	http.Redirect(
		w,
		r,
		"/login?registered=1",
		http.StatusSeeOther,
	)
}

// login проверяет учётные данные,
// создаёт серверную сессию и устанавливает cookie.
func (s *Server) login(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.auth == nil {
		internalError(w)
		return
	}

	email, emailOK := postField(
		r, "email",
	)

	password, passwordOK := postField(
		r, "password",
	)

	if !emailOK || !passwordOK {
		http.Error(
			w,
			"Некорректные данные формы",
			http.StatusBadRequest,
		)

		return
	}

	result, err := s.auth.Login(
		r.Context(),
		email,
		password,
	)

	if errors.Is(
		err,
		services.ErrInvalidCredentials,
	) {
		token, ok := readTokenCookie(
			r,
			guestCookieName,
		)

		if !ok {
			http.Error(
				w,
				"Запрос отклонён проверкой CSRF",
				http.StatusForbidden,
			)

			return
		}

		renderAuthPage(
			w,
			r,
			"login",
			http.StatusUnauthorized,
			authPageData{
				Email:     email,
				CSRFToken: token,
				Error: "Неверная электронная " +
					"почта или пароль",
			},
		)

		return
	}

	if err != nil || result == nil {
		internalError(w)
		return
	}

	// При повторном входе в том же браузере
	// прежняя сессия отзывается.
	oldToken, hasOldToken := readTokenCookie(
		r,
		sessionCookieName,
	)

	if hasOldToken && oldToken != result.Token {
		if err := s.auth.Logout(
			r.Context(),
			oldToken,
		); err != nil {
			_ = s.auth.Logout(
				r.Context(),
				result.Token,
			)

			internalError(w)
			return
		}
	}

	if err := setSessionCookie(
		w,
		r,
		result.Token,
		result.ExpiresAt,
	); err != nil {
		_ = s.auth.Logout(
			r.Context(),
			result.Token,
		)

		internalError(w)
		return
	}

	clearGuestCookie(w, r)

	http.Redirect(
		w,
		r,
		"/",
		http.StatusSeeOther,
	)
}

// home отображает временную защищённую
// главную страницу приложения.
func (s *Server) home(
	w http.ResponseWriter,
	r *http.Request,
) {
	identity, ok := identityFromRequest(r)

	if !ok {
		unauthorizedResponse(w, r)
		return
	}

	renderAuthPage(
		w,
		r,
		"home",
		http.StatusOK,
		authPageData{
			Identity:  identity,
			CSRFToken: identity.CSRFToken,
			IsAdmin: identity.Role ==
				models.RoleAdmin,
		},
	)
}

// logout отзывает серверную сессию.
// Маршрут защищён аутентификацией и CSRF.
func (s *Server) logout(
	w http.ResponseWriter,
	r *http.Request,
) {
	if s.auth == nil {
		internalError(w)
		return
	}

	token, ok := readTokenCookie(
		r,
		sessionCookieName,
	)

	if !ok {
		unauthorizedResponse(w, r)
		return
	}

	if err := s.auth.Logout(
		r.Context(),
		token,
	); err != nil {
		internalError(w)
		return
	}

	clearSessionCookie(w, r)
	clearGuestCookie(w, r)

	http.Redirect(
		w,
		r,
		"/login",
		http.StatusSeeOther,
	)
}
