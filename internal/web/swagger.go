package web

import (
	"embed"
	"net/http"
	"strconv"
)

// swaggerFiles содержит спецификацию и локальную копию Swagger UI 5.36.0.
// Зависимости от CDN, внешнего валидатора и Go-фреймворков нет.
//
//go:embed swagger/*
var swaggerFiles embed.FS

// registerSwaggerRoutes подключает только документацию. Все маршруты проходят
// через прежний requestSecurity; сессии, роли и CSRF приложения не изменяются.
func registerSwaggerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /swagger/{$}", func(w http.ResponseWriter, r *http.Request) {
		serveSwaggerFile(w, r, "index.html", "text/html; charset=utf-8")
	})
	mux.HandleFunc("GET /swagger/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		serveSwaggerFile(w, r, "openapi.json", "application/json; charset=utf-8")
	})
	mux.HandleFunc("GET /swagger/{asset}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("asset") {
		case "init.js":
			serveSwaggerFile(w, r, "init.js", "text/javascript; charset=utf-8")
		case "docs.css":
			serveSwaggerFile(w, r, "docs.css", "text/css; charset=utf-8")
		case "favicon.svg":
			serveSwaggerFile(w, r, "favicon.svg", "image/svg+xml")
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /swagger/vendor/{asset}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("asset") {
		case "swagger-ui-bundle.js":
			serveSwaggerFile(w, r, "vendor/swagger-ui-bundle.js", "text/javascript; charset=utf-8")
		case "swagger-ui.css":
			serveSwaggerFile(w, r, "vendor/swagger-ui.css", "text/css; charset=utf-8")
		case "LICENSE", "NOTICE", "swagger-ui-bundle.js.LICENSE.txt":
			serveSwaggerFile(w, r, "vendor/"+r.PathValue("asset"), "text/plain; charset=utf-8")
		default:
			http.NotFound(w, r)
		}
	})
}

// serveSwaggerFile вызывается только с разрешёнными путями, а не с путём
// из запроса. HEAD сохраняет заголовки GET и не возвращает тело.
func serveSwaggerFile(w http.ResponseWriter, r *http.Request, name, contentType string) {
	data, err := swaggerFiles.ReadFile("swagger/" + name)
	if err != nil {
		internalError(w)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
