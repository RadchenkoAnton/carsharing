package web

import (
	_ "embed"
	"net/http"
	"strconv"
)

//go:embed static/app.css
var appStylesheet []byte

// serveStylesheet отдаёт встроенный CSS-файл.
//
// Файл не содержит пользовательских данных,
// секретов или функций предметной области.
func serveStylesheet(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.Header().Set(
		"Content-Type",
		"text/css; charset=utf-8",
	)

	w.Header().Set(
		"Content-Length",
		strconv.Itoa(len(appStylesheet)),
	)

	w.Header().Set(
		"Cache-Control",
		"no-store",
	)

	w.WriteHeader(http.StatusOK)

	if r.Method != http.MethodHead {
		_, _ = w.Write(appStylesheet)
	}
}

//go:embed static/app.js
var appJavaScript []byte

// serveJavaScript отдаёт встроенный файл
// интерактивных элементов интерфейса.
func serveJavaScript(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.Header().Set(
		"Content-Type",
		"text/javascript; charset=utf-8",
	)

	w.Header().Set(
		"Content-Length",
		strconv.Itoa(len(appJavaScript)),
	)

	w.Header().Set(
		"Cache-Control",
		"no-store",
	)

	w.WriteHeader(http.StatusOK)

	if r.Method != http.MethodHead {
		_, _ = w.Write(appJavaScript)
	}
}
