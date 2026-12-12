package web

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type attemptWindow struct {
	Count     int
	ExpiresAt time.Time
}

// attemptLimiter ограничивает количество
// запросов от одного сетевого адреса.
type attemptLimiter struct {
	mu      sync.Mutex
	windows map[string]attemptWindow
	limit   int
	period  time.Duration
	maxKeys int
}

func newAttemptLimiter(
	limit int,
	period time.Duration,
	maxKeys int,
) *attemptLimiter {
	if limit < 1 ||
		period <= 0 ||
		maxKeys < 1 {
		panic(
			"invalid attempt limiter configuration",
		)
	}

	return &attemptLimiter{
		windows: make(
			map[string]attemptWindow,
		),
		limit:   limit,
		period:  period,
		maxKeys: maxKeys,
	}
}

// allow использует фиксированное временное окно.
// Хранилище ограничено по количеству ключей.
func (l *attemptLimiter) allow(
	key string,
	now time.Time,
) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	window, exists := l.windows[key]

	if exists && !now.Before(window.ExpiresAt) {
		delete(l.windows, key)

		exists = false
	}

	if !exists {
		if len(l.windows) >= l.maxKeys {
			for storedKey, storedWindow := range l.windows {
				if !now.Before(
					storedWindow.ExpiresAt,
				) {
					delete(
						l.windows,
						storedKey,
					)
				}
			}
		}

		if len(l.windows) >= l.maxKeys {
			return false
		}

		window = attemptWindow{
			ExpiresAt: now.Add(l.period),
		}
	}

	if window.Count >= l.limit {
		return false
	}

	window.Count++

	l.windows[key] = window

	return true
}

// remoteIP извлекает адрес непосредственного
// сетевого соединения.
//
// Заголовки X-Forwarded-For и X-Real-IP
// намеренно не используются.
func remoteIP(
	r *http.Request,
) (string, bool) {
	host, _, err := net.SplitHostPort(
		r.RemoteAddr,
	)

	if err != nil {
		return "", false
	}

	ip := net.ParseIP(host)

	if ip == nil {
		return "", false
	}

	return ip.String(), true
}

// limitAttempts ограничивает частоту запросов
// к будущим формам авторизации и регистрации.
func limitAttempts(
	limiter *attemptLimiter,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			ip, ok := remoteIP(r)

			if !ok {
				http.Error(
					w,
					"Не удалось определить адрес клиента",
					http.StatusBadRequest,
				)

				return
			}

			if !limiter.allow(ip, time.Now()) {
				seconds := int64(
					limiter.period / time.Second,
				)

				if limiter.period%time.Second != 0 {
					seconds++
				}

				w.Header().Set(
					"Retry-After",
					strconv.FormatInt(seconds, 10),
				)

				http.Error(
					w,
					"Слишком много попыток. Повторите запрос позже.",
					http.StatusTooManyRequests,
				)

				return
			}

			next.ServeHTTP(w, r)
		},
	)
}
