package web

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

type documentedOperation struct {
	GoRoute     string                `json:"x-go-route"`
	Role        string                `json:"x-role"`
	OperationID string                `json:"operationId"`
	Security    []map[string][]string `json:"security"`
	Parameters  []struct {
		Name     string `json:"name"`
		In       string `json:"in"`
		Required bool   `json:"required"`
	} `json:"parameters"`
	RequestBody *struct {
		Required bool                       `json:"required"`
		Content  map[string]json.RawMessage `json:"content"`
	} `json:"requestBody"`
	Responses map[string]json.RawMessage `json:"responses"`
}

type documentedSpec struct {
	OpenAPI string `json:"openapi"`
	Info    struct {
		Title string `json:"title"`
	} `json:"info"`
	Paths map[string]map[string]documentedOperation `json:"paths"`
}

func readDocumentedSpec(t *testing.T) documentedSpec {
	t.Helper()
	data, err := swaggerFiles.ReadFile("swagger/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec documentedSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.OpenAPI != "3.0.3" || spec.Info.Title != "CarSharing" {
		t.Fatalf("unexpected specification identity: %s %s", spec.OpenAPI, spec.Info.Title)
	}
	return spec
}

// Сопоставление берёт маршруты и middleware из AST реального server.go.
// Новый маршрут, роль или удаление операции должны потребовать обновления документации.
func TestOpenAPIMatchesRegisteredRoutes(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "server.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	type policy struct{ auth, admin, client, guest bool }
	routes := map[string]policy{}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		receiver, ok := selector.X.(*ast.Ident)
		if !ok || receiver.Name != "mux" || (selector.Sel.Name != "Handle" && selector.Sel.Name != "HandleFunc") {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			t.Fatal("route is not a string literal")
		}
		pattern, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatal(err)
		}
		var p policy
		ast.Inspect(call.Args[1], func(n ast.Node) bool {
			nested, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name, ok := nested.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			switch name.Name {
			case "requireAuth":
				p.auth = true
			case "requireAdmin":
				p.admin = true
			case "requireClientRoute":
				p.client = true
			case "requireGuestCSRF":
				p.guest = true
			}
			return true
		})
		routes[pattern] = p
		return true
	})
	expected := map[string]string{}
	for registered := range routes {
		normalized := strings.ReplaceAll(registered, "/{$}", "/")
		if strings.Contains(normalized, "{kind}") {
			for _, kind := range []string{"cars", "tariffs", "zones"} {
				expected[strings.ReplaceAll(normalized, "{kind}", kind)] = registered
			}
		} else {
			expected[normalized] = registered
		}
	}
	spec := readDocumentedSpec(t)
	seenIDs := map[string]bool{}
	for path, methods := range spec.Paths {
		for method, operation := range methods {
			key := strings.ToUpper(method) + " " + path
			registered, exists := expected[key]
			if !exists {
				t.Errorf("documented route is not registered: %s", key)
				continue
			}
			delete(expected, key)
			if operation.GoRoute != registered {
				t.Errorf("wrong Go route for %s: %s", key, operation.GoRoute)
			}
			if operation.OperationID == "" || seenIDs[operation.OperationID] {
				t.Errorf("invalid operationId: %s", operation.OperationID)
			}
			seenIDs[operation.OperationID] = true
			p := routes[registered]
			role, scheme := "PUBLIC", ""
			switch {
			case p.admin:
				role, scheme = "ADMIN", "SessionCookie"
			case p.client:
				role, scheme = "USER", "SessionCookie"
			case p.auth:
				role, scheme = "USER, ADMIN", "SessionCookie"
			case p.guest:
				role, scheme = "Гость", "GuestCSRFCookie"
			}
			if operation.Role != role {
				t.Errorf("wrong role for %s: %s", key, operation.Role)
			}
			if scheme == "" {
				if len(operation.Security) != 0 {
					t.Errorf("unexpected authentication on %s", key)
				}
			} else if len(operation.Security) != 1 {
				t.Errorf("missing authentication on %s", key)
			} else if _, ok := operation.Security[0][scheme]; !ok {
				t.Errorf("wrong authentication on %s", key)
			}
			if method == "post" {
				if operation.RequestBody == nil || !operation.RequestBody.Required {
					t.Errorf("missing form body: %s", key)
				} else if _, ok := operation.RequestBody.Content["application/x-www-form-urlencoded"]; !ok || len(operation.RequestBody.Content) != 1 {
					t.Errorf("wrong form media type: %s", key)
				}
			}
			if len(operation.Responses) == 0 {
				t.Errorf("missing responses: %s", key)
			}
			for _, segment := range strings.Split(path, "/") {
				if !strings.HasPrefix(segment, "{") {
					continue
				}
				name := strings.Trim(segment, "{}")
				found := false
				for _, parameter := range operation.Parameters {
					if parameter.Name == name && parameter.In == "path" && parameter.Required {
						found = true
					}
				}
				if !found {
					t.Errorf("missing required path parameter %s on %s", name, key)
				}
			}
		}
	}
	for missing := range expected {
		t.Errorf("route missing from OpenAPI: %s", missing)
	}
}

func TestSwaggerEmbeddedResourcesAndSecurity(t *testing.T) {
	server := New(nil)
	health := httptest.NewRecorder()
	server.Handler().ServeHTTP(health, httptest.NewRequest("GET", "http://127.0.0.1:8080/healthz", nil))
	paths := map[string]string{
		"/swagger/": "text/html", "/swagger/openapi.json": "application/json", "/swagger/init.js": "text/javascript", "/swagger/docs.css": "text/css", "/swagger/favicon.svg": "image/svg+xml",
		"/swagger/vendor/swagger-ui-bundle.js": "text/javascript", "/swagger/vendor/swagger-ui.css": "text/css", "/swagger/vendor/LICENSE": "text/plain", "/swagger/vendor/NOTICE": "text/plain", "/swagger/vendor/swagger-ui-bundle.js.LICENSE.txt": "text/plain",
	}
	for path, contentType := range paths {
		for _, method := range []string{"GET", "HEAD"} {
			t.Run(method+path, func(t *testing.T) {
				w := httptest.NewRecorder()
				server.Handler().ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1:8080"+path, nil))
				if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), contentType) {
					t.Fatalf("unexpected response: %d %s", w.Code, w.Header().Get("Content-Type"))
				}
				for _, key := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy", "Permissions-Policy", "Cache-Control"} {
					if w.Header().Get(key) != health.Header().Get(key) {
						t.Errorf("security header changed: %s", key)
					}
				}
				if w.Header().Get("Set-Cookie") != "" {
					t.Error("documentation must not create sessions")
				}
				if method == "HEAD" && w.Body.Len() != 0 {
					t.Error("HEAD response has a body")
				}
				if method == "GET" && w.Body.Len() == 0 {
					t.Error("empty embedded resource")
				}
			})
		}
	}
	for _, path := range []string{"/swagger/no-such-file", "/swagger/vendor/package.json", "/swagger/vendor/VERSION.txt", "/swagger/main.go", "/swagger/vendor/sub/file"} {
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8080"+path, nil))
		if w.Code != 404 {
			t.Errorf("unexpected exposure: %s %d", path, w.Code)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1:8080/swagger/", nil))
		if w.Code != 405 {
			t.Errorf("documentation accepts mutation: %s %d", method, w.Code)
		}
	}
	w := httptest.NewRecorder()
	server.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://example.test/swagger/", nil))
	if w.Code != 400 {
		t.Error("Host protection bypassed")
	}
	w = httptest.NewRecorder()
	server.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8080/cars", nil))
	if w.Code != 303 || w.Header().Get("Location") != "/login" {
		t.Error("existing authentication changed")
	}
}

func TestSwaggerReadOnlyAndLocalConfiguration(t *testing.T) {
	config, err := swaggerFiles.ReadFile("swagger/init.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{`url: "/swagger/openapi.json"`, "supportedSubmitMethods: []", "tryItOutEnabled: false", "validatorUrl: null", "persistAuthorization: false", "queryConfigEnabled: false"} {
		if !strings.Contains(string(config), expected) {
			t.Errorf("unsafe Swagger configuration: %s", expected)
		}
	}
	html, err := swaggerFiles.ReadFile("swagger/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(html), "https://") || strings.Contains(string(html), "<script>") || strings.Contains(string(html), "<style>") {
		t.Error("external resources or inline executable content in docs page")
	}
}
