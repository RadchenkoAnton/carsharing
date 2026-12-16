package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"carsharing/internal/services"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 10 * time.Second
	maxHeaderBytes    = 32 * 1024
)

// Server объединяет HTTP-маршруты
// и прикладные сервисы CarSharing.
type Server struct {
	auth                authHTTPService
	services            *services.Services
	handler             http.Handler
	loginLimiter        *attemptLimiter
	registrationLimiter *attemptLimiter
}

// New создаёт HTTP-сервер приложения.
func New(svc *services.Services) *Server {
	var auth authHTTPService

	if svc != nil && svc.Auth != nil {
		auth = svc.Auth
	}

	return newServer(svc, auth)
}

// newServer позволяет тестировать HTTP-маршруты
// с подставной реализацией авторизации.
func newServer(
	svc *services.Services,
	auth authHTTPService,
) *Server {
	server := &Server{
		services: svc,
		auth:     auth,

		loginLimiter: newAttemptLimiter(
			10,
			time.Minute,
			1024,
		),

		registrationLimiter: newAttemptLimiter(
			5,
			time.Minute,
			1024,
		),
	}

	mux := http.NewServeMux()

	mux.Handle(
		"GET /{$}",
		requireAuth(
			server.auth,
			http.HandlerFunc(server.home),
		),
	)

	mux.HandleFunc(
		"GET /healthz",
		server.health,
	)

	mux.HandleFunc(
		"GET /login",
		server.loginPage,
	)

	mux.HandleFunc(
		"GET /register",
		server.registerPage,
	)

	mux.Handle(
		"POST /login",
		requireGuestCSRF(
			limitAttempts(
				server.loginLimiter,
				http.HandlerFunc(server.login),
			),
		),
	)

	mux.Handle(
		"POST /register",
		requireGuestCSRF(
			limitAttempts(
				server.registrationLimiter,
				http.HandlerFunc(server.register),
			),
		),
	)

	mux.Handle(
		"POST /logout",
		requireAuth(
			server.auth,
			requireSessionCSRF(
				http.HandlerFunc(server.logout),
			),
		),
	)

	mux.Handle(
		"GET /cars",
		requireAuth(
			server.auth,
			http.HandlerFunc(server.carsPage),
		),
	)

	mux.Handle(
		"GET /cars/{id}",
		requireAuth(
			server.auth,
			http.HandlerFunc(server.carPage),
		),
	)

	mux.Handle(
		"GET /rentals",
		requireAuth(
			server.auth,
			http.HandlerFunc(server.rentalsPage),
		),
	)

	mux.Handle(
		"GET /rentals/{id}",
		requireAuth(
			server.auth,
			http.HandlerFunc(server.rentalPage),
		),
	)

	mux.Handle(
		"POST /rentals/start",
		requireAuth(
			server.auth,
			requireClientRoute(
				requireSessionCSRF(
					http.HandlerFunc(
						server.startRental,
					),
				),
			),
		),
	)

	mux.Handle(
		"POST /rentals/{id}/finish",
		requireAuth(
			server.auth,
			requireClientRoute(
				requireSessionCSRF(
					http.HandlerFunc(
						server.finishRental,
					),
				),
			),
		),
	)

	mux.Handle(
		"GET /admin/{kind}",
		requireAuth(
			server.auth,
			requireAdmin(
				http.HandlerFunc(server.adminList),
			),
		),
	)

	mux.Handle(
		"GET /admin/{kind}/new",
		requireAuth(
			server.auth,
			requireAdmin(
				http.HandlerFunc(server.adminForm),
			),
		),
	)

	mux.Handle(
		"POST /admin/{kind}/new",
		requireAuth(
			server.auth,
			requireAdmin(
				requireSessionCSRF(
					http.HandlerFunc(server.adminForm),
				),
			),
		),
	)

	mux.Handle(
		"GET /admin/{kind}/{id}/edit",
		requireAuth(
			server.auth,
			requireAdmin(
				http.HandlerFunc(server.adminForm),
			),
		),
	)

	mux.Handle(
		"POST /admin/{kind}/{id}/edit",
		requireAuth(
			server.auth,
			requireAdmin(
				requireSessionCSRF(
					http.HandlerFunc(server.adminForm),
				),
			),
		),
	)

	mux.Handle(
		"POST /admin/{kind}/{id}/delete",
		requireAuth(
			server.auth,
			requireAdmin(
				requireSessionCSRF(
					http.HandlerFunc(server.adminDelete),
				),
			),
		),
	)

	mux.Handle(
		"GET /profile",
		requireAuth(
			server.auth,
			http.HandlerFunc(server.profilePage),
		),
	)

	mux.Handle(
		"POST /profile",
		requireAuth(
			server.auth,
			requireSessionCSRF(
				http.HandlerFunc(server.updateProfile),
			),
		),
	)

	mux.Handle(
		"POST /profile/password",
		requireAuth(
			server.auth,
			requireSessionCSRF(
				http.HandlerFunc(server.changePassword),
			),
		),
	)

	mux.Handle(
		"GET /admin/users",
		requireAuth(
			server.auth,
			requireAdmin(
				http.HandlerFunc(server.adminUsersPage),
			),
		),
	)

	mux.Handle(
		"POST /admin/users/{id}/role",
		requireAuth(
			server.auth,
			requireAdmin(
				requireSessionCSRF(
					http.HandlerFunc(
						server.adminChangeRole,
					),
				),
			),
		),
	)

	mux.Handle(
		"GET /stats",
		requireAuth(
			server.auth,
			http.HandlerFunc(
				server.statisticsPage,
			),
		),
	)

	mux.Handle(
		"GET /about",
		requireAuth(
			server.auth,
			http.HandlerFunc(
				server.authorPage,
			),
		),
	)

	mux.HandleFunc(
		"GET /static/app.css",
		serveStylesheet,
	)

	mux.HandleFunc(
		"GET /static/app.js",
		serveJavaScript,
	)

	registerSwaggerRoutes(mux)

	server.handler = requestSecurity(mux)

	return server
}

// Handler возвращает обработчик HTTP-запросов.
// Метод также используется автоматизированными тестами.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// health проверяет доступность HTTP-сервера.
// Это проверка liveness, а не состояния базы данных.
func (s *Server) health(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.Header().Set(
		"Content-Type",
		"text/plain; charset=utf-8",
	)

	w.Header().Set(
		"Cache-Control",
		"no-store",
	)

	w.WriteHeader(http.StatusOK)

	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, "OK\n")
	}
}

// localAddress формирует адрес исключительно
// для локального запуска приложения.
func localAddress(port string) (string, error) {
	number, err := strconv.Atoi(port)

	if err != nil ||
		number < 1 ||
		number > 65535 {
		return "", errors.New(
			"недопустимый порт HTTP-сервера",
		)
	}

	return net.JoinHostPort(
		"127.0.0.1",
		strconv.Itoa(number),
	), nil
}

// Run запускает HTTP-сервер и ожидает завершения
// контекста либо возникновения ошибки сервера.
func (s *Server) Run(
	ctx context.Context,
	port string,
) error {
	address, err := localAddress(port)
	if err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	listener, err := net.Listen(
		"tcp",
		address,
	)
	if err != nil {
		return fmt.Errorf(
			"не удалось открыть HTTP-порт: %w",
			err,
		)
	}

	httpServer := &http.Server{
		Addr:              address,
		Handler:           s.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}

	done := make(chan error, 1)

	go func() {
		done <- httpServer.Serve(listener)
	}()

	log.Printf(
		"CarSharing доступен по адресу http://%s",
		address,
	)

	select {
	case err := <-done:
		if errors.Is(
			err,
			http.ErrServerClosed,
		) {
			return nil
		}

		return err

	case <-ctx.Done():
		log.Println(
			"Завершение работы HTTP-сервера",
		)

		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			shutdownTimeout,
		)
		defer cancel()

		if err := httpServer.Shutdown(
			shutdownCtx,
		); err != nil {
			_ = httpServer.Close()

			<-done

			return fmt.Errorf(
				"ошибка завершения HTTP-сервера: %w",
				err,
			)
		}

		err := <-done

		if err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			return err
		}

		log.Println(
			"HTTP-сервер успешно остановлен",
		)

		return nil
	}
}
