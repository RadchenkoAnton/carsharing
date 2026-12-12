package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"

	"carsharing/internal/models"
	"carsharing/internal/services"
)

const maxRequestBody = 64 * 1024

// requestIdentity содержит сведения о пользователе,
// полученные исключительно из проверенной сессии.
type requestIdentity struct {
	UserID    uint
	FullName  string
	Email     string
	Role      string
	CSRFToken string
}

// identityContextKey исключает конфликт ключей
// контекста с другими пакетами.
type identityContextKey struct{}

// sessionAuthenticator позволяет использовать
// настоящий AuthService и тестовую реализацию.
type sessionAuthenticator interface {
	Authenticate(
		ctx context.Context,
		token string,
	) (*models.Session, error)
}

// identityFromRequest возвращает сведения
// об аутентифицированном пользователе.
func identityFromRequest(
	r *http.Request,
) (requestIdentity, bool) {
	identity, ok := r.Context().
		Value(identityContextKey{}).(requestIdentity)

	return identity, ok
}

// validLocalHost разрешает только адрес,
// используемый локальным HTTP-сервером.
func validLocalHost(host string) bool {
	if host == "127.0.0.1" {
		return true
	}

	name, port, err := net.SplitHostPort(host)

	if err != nil || name != "127.0.0.1" {
		return false
	}

	number, err := strconv.Atoi(port)

	return err == nil &&
		number >= 1 &&
		number <= 65535 &&
		strconv.Itoa(number) == port
}

// securityHeaders добавляет общие защитные
// заголовки ко всем HTTP-ответам.
func securityHeaders(
	w http.ResponseWriter,
) {
	w.Header().Set(
		"X-Content-Type-Options",
		"nosniff",
	)

	w.Header().Set(
		"X-Frame-Options",
		"DENY",
	)

	w.Header().Set(
		"Referrer-Policy",
		"same-origin",
	)

	w.Header().Set(
		"Permissions-Policy",
		"camera=(), microphone=(), geolocation=()",
	)

	w.Header().Set(
		"Content-Security-Policy",
		"default-src 'self'; "+
			"script-src 'self'; "+
			"style-src 'self'; "+
			"img-src 'self'; "+
			"object-src 'none'; "+
			"base-uri 'none'; "+
			"frame-ancestors 'none'; "+
			"form-action 'self'",
	)

	w.Header().Set(
		"Cache-Control",
		"no-store",
	)
}

// requestSecurity выполняет общие проверки
// до передачи запроса маршрутизатору.
func requestSecurity(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			securityHeaders(w)

			if !validLocalHost(r.Host) {
				http.Error(
					w,
					"Недопустимый адрес приложения",
					http.StatusBadRequest,
				)

				return
			}

			if r.ContentLength > maxRequestBody {
				http.Error(
					w,
					"Размер запроса превышает допустимый предел",
					http.StatusRequestEntityTooLarge,
				)

				return
			}

			if r.Body != nil {
				r.Body = http.MaxBytesReader(
					w,
					r.Body,
					maxRequestBody,
				)
			}

			next.ServeHTTP(w, r)
		},
	)
}

// unauthorizedResponse направляет посетителя
// на страницу входа либо возвращает HTTP 401.
func unauthorizedResponse(
	w http.ResponseWriter,
	r *http.Request,
) {
	if r.Method == http.MethodGet ||
		r.Method == http.MethodHead {
		http.Redirect(
			w,
			r,
			"/login",
			http.StatusSeeOther,
		)

		return
	}

	http.Error(
		w,
		"Необходимо войти в систему",
		http.StatusUnauthorized,
	)
}

// requireAuth проверяет серверную сессию
// и помещает сведения о пользователе в контекст.
func requireAuth(
	auth sessionAuthenticator,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			token, ok := readTokenCookie(
				r,
				sessionCookieName,
			)

			if !ok {
				unauthorizedResponse(w, r)
				return
			}

			if auth == nil {
				http.Error(
					w,
					"Внутренняя ошибка сервера",
					http.StatusInternalServerError,
				)

				return
			}

			session, err := auth.Authenticate(
				r.Context(),
				token,
			)

			if errors.Is(
				err,
				services.ErrUnauthorized,
			) {
				clearSessionCookie(w, r)

				unauthorizedResponse(w, r)

				return
			}

			if err != nil || session == nil {
				http.Error(
					w,
					"Внутренняя ошибка сервера",
					http.StatusInternalServerError,
				)

				return
			}

			user := session.User

			if user.ID == 0 ||
				user.ID != session.UserID ||
				!validHexToken(session.CSRFToken) {
				http.Error(
					w,
					"Внутренняя ошибка сервера",
					http.StatusInternalServerError,
				)

				return
			}

			if user.Role != models.RoleUser &&
				user.Role != models.RoleAdmin {
				http.Error(
					w,
					"Недостаточно прав доступа",
					http.StatusForbidden,
				)

				return
			}

			identity := requestIdentity{
				UserID:    user.ID,
				FullName:  user.FullName,
				Email:     user.Email,
				Role:      user.Role,
				CSRFToken: session.CSRFToken,
			}

			ctx := context.WithValue(
				r.Context(),
				identityContextKey{},
				identity,
			)

			next.ServeHTTP(
				w,
				r.WithContext(ctx),
			)
		},
	)
}

// requireAdmin разрешает выполнение
// операции только администратору.
func requireAdmin(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			identity, ok := identityFromRequest(r)

			if !ok {
				unauthorizedResponse(w, r)
				return
			}

			if identity.Role != models.RoleAdmin {
				data := newCatalogData(r)

				data.ErrorMessage =
					"Недостаточно прав доступа"

				data.BackURL = "/"

				renderAuthPage(
					w,
					r,
					"app-error",
					http.StatusForbidden,
					data,
				)

				return
			}

			next.ServeHTTP(w, r)
		},
	)
}
