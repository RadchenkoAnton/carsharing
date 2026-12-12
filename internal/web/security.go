package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"time"
)

const (
	sessionCookieName = "carsharing_session"
	guestCookieName   = "carsharing_guest_csrf"
	guestTokenTTL     = 30 * time.Minute
)

// validHexToken проверяет формат токена,
// состоящего из 32 байтов в hex-представлении.
func validHexToken(token string) bool {
	if len(token) != 64 {
		return false
	}

	_, err := hex.DecodeString(token)

	return err == nil
}

// readTokenCookie отклоняет некорректные
// и неоднозначные cookie.
func readTokenCookie(
	r *http.Request,
	name string,
) (string, bool) {
	var token string
	count := 0

	for _, cookie := range r.Cookies() {
		if cookie.Name == name {
			count++
			token = cookie.Value
		}
	}

	if count != 1 || !validHexToken(token) {
		return "", false
	}

	return token, true
}

// setSessionCookie передаёт клиенту токен
// созданной серверной сессии.
func setSessionCookie(
	w http.ResponseWriter,
	r *http.Request,
	token string,
	expiresAt time.Time,
) error {
	if !validHexToken(token) {
		return errors.New(
			"некорректный токен сессии",
		)
	}

	remaining := time.Until(expiresAt)

	if remaining < time.Second {
		return errors.New(
			"истёк срок действия сессии",
		)
	}

	http.SetCookie(
		w,
		&http.Cookie{
			Name:     sessionCookieName,
			Value:    token,
			Path:     "/",
			Expires:  expiresAt.UTC(),
			MaxAge:   int(remaining / time.Second),
			HttpOnly: true,
			Secure:   r.TLS != nil,
			SameSite: http.SameSiteStrictMode,
		},
	)

	return nil
}

// clearTokenCookie удаляет cookie
// с соответствующими параметрами области действия.
func clearTokenCookie(
	w http.ResponseWriter,
	r *http.Request,
	name string,
) {
	http.SetCookie(
		w,
		&http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			Expires:  time.Unix(1, 0).UTC(),
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   r.TLS != nil,
			SameSite: http.SameSiteStrictMode,
		},
	)
}

func clearSessionCookie(
	w http.ResponseWriter,
	r *http.Request,
) {
	clearTokenCookie(
		w,
		r,
		sessionCookieName,
	)
}

func clearGuestCookie(
	w http.ResponseWriter,
	r *http.Request,
) {
	clearTokenCookie(
		w,
		r,
		guestCookieName,
	)
}

// guestCSRFToken возвращает токен для форм,
// доступных до входа в систему.
//
// Токен передаётся одновременно через cookie
// и скрытое поле HTML-формы.
func guestCSRFToken(
	w http.ResponseWriter,
	r *http.Request,
) (string, error) {
	if token, ok := readTokenCookie(
		r,
		guestCookieName,
	); ok {
		return token, nil
	}

	data := make([]byte, 32)

	if _, err := rand.Read(data); err != nil {
		return "", err
	}

	token := hex.EncodeToString(data)

	http.SetCookie(
		w,
		&http.Cookie{
			Name:     guestCookieName,
			Value:    token,
			Path:     "/",
			MaxAge:   int(guestTokenTTL / time.Second),
			Expires:  time.Now().UTC().Add(guestTokenTTL),
			HttpOnly: true,
			Secure:   r.TLS != nil,
			SameSite: http.SameSiteStrictMode,
		},
	)

	return token, nil
}

// sameOrigin проверяет происхождение
// HTTP-запроса изменения данных.
//
// Не использует X-Forwarded-Host
// и X-Forwarded-Proto.
func sameOrigin(r *http.Request) bool {
	if !validLocalHost(r.Host) {
		return false
	}

	scheme := "http"

	if r.TLS != nil {
		scheme = "https"
	}

	expected := scheme + "://" + r.Host

	origins := r.Header.Values("Origin")

	if len(origins) > 0 {
		return len(origins) == 1 &&
			origins[0] == expected
	}

	referers := r.Header.Values("Referer")

	if len(referers) != 1 {
		return false
	}

	referer, err := url.Parse(referers[0])

	if err != nil || referer.User != nil {
		return false
	}

	return referer.Scheme == scheme &&
		referer.Host == r.Host
}

// parseFormSafely принимает только обычные
// HTML-формы с ограниченным размером тела.
func parseFormSafely(
	w http.ResponseWriter,
	r *http.Request,
) bool {
	mediaType, _, err := mime.ParseMediaType(
		r.Header.Get("Content-Type"),
	)

	if err != nil ||
		mediaType != "application/x-www-form-urlencoded" {
		http.Error(
			w,
			"Неподдерживаемый формат запроса",
			http.StatusUnsupportedMediaType,
		)

		return false
	}

	if err := r.ParseForm(); err != nil {
		var sizeError *http.MaxBytesError

		if errors.As(err, &sizeError) {
			http.Error(
				w,
				"Размер запроса превышает допустимый предел",
				http.StatusRequestEntityTooLarge,
			)

			return false
		}

		http.Error(
			w,
			"Некорректные данные запроса",
			http.StatusBadRequest,
		)

		return false
	}

	return true
}

// equalTokens сравнивает корректные токены
// за постоянное время.
func equalTokens(
	expected string,
	provided string,
) bool {
	if !validHexToken(expected) ||
		!validHexToken(provided) {
		return false
	}

	return subtle.ConstantTimeCompare(
		[]byte(expected),
		[]byte(provided),
	) == 1
}

// checkFormCSRF проверяет Origin или Referer,
// формат формы и единственное поле csrf_token.
func checkFormCSRF(
	w http.ResponseWriter,
	r *http.Request,
	expected string,
) bool {
	if !sameOrigin(r) {
		http.Error(
			w,
			"Запрос отклонён проверкой безопасности",
			http.StatusForbidden,
		)

		return false
	}

	if !parseFormSafely(w, r) {
		return false
	}

	tokens := r.PostForm["csrf_token"]

	if len(tokens) != 1 ||
		!equalTokens(expected, tokens[0]) {
		http.Error(
			w,
			"Запрос отклонён проверкой CSRF",
			http.StatusForbidden,
		)

		return false
	}

	return true
}

// requireGuestCSRF защищает будущие формы
// входа и регистрации до создания сессии.
func requireGuestCSRF(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			if r.Method != http.MethodPost {
				w.Header().Set(
					"Allow",
					http.MethodPost,
				)

				http.Error(
					w,
					"Недопустимый метод запроса",
					http.StatusMethodNotAllowed,
				)

				return
			}

			expected, ok := readTokenCookie(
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

			if !checkFormCSRF(
				w, r, expected,
			) {
				return
			}

			next.ServeHTTP(w, r)
		},
	)
}

// requireSessionCSRF защищает операции
// авторизованного пользователя.
//
// Middleware должен применяться после requireAuth.
func requireSessionCSRF(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			if r.Method != http.MethodPost {
				w.Header().Set(
					"Allow",
					http.MethodPost,
				)

				http.Error(
					w,
					"Недопустимый метод запроса",
					http.StatusMethodNotAllowed,
				)

				return
			}

			identity, ok := identityFromRequest(r)

			if !ok {
				unauthorizedResponse(w, r)
				return
			}

			if !checkFormCSRF(
				w,
				r,
				identity.CSRFToken,
			) {
				return
			}

			next.ServeHTTP(w, r)
		},
	)
}
