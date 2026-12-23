package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestStaticRoutes(t *testing.T) {
	// 路由用相對路徑 ./web/dist，切到暫存目錄就不依賴真的建置產物
	t.Chdir(t.TempDir())
	for name, body := range map[string]string{
		"web/dist/index.html":       "<html>index</html>",
		"web/dist/favicon.svg":      "<svg/>",
		"web/dist/assets/app.js":    "plain-js",
		"web/dist/assets/app.js.gz": "gzipped-js",
		"web/dist/assets/app.css":   "plain-css",
		"web/dist/assets/sub/x.js":  "x",
		"web/dist/secret.txt":       "secret",
		"secret.txt":                "secret",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	SetupRouter(r, nil, nil)
	do := func(method, path, acceptEncoding string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if acceptEncoding != "" {
			req.Header.Set("Accept-Encoding", acceptEncoding)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	const immutable = "public, max-age=31536000, immutable"

	for _, c := range []struct {
		path, accept, body, encoding, ctype string
	}{
		{"/assets/app.js", "", "plain-js", "", "javascript"},
		{"/assets/app.js", "gzip, deflate, br", "gzipped-js", "gzip", "javascript"},
		{"/assets/app.js", "br;q=1, GZIP;q=0.5", "gzipped-js", "gzip", "javascript"},
		{"/assets/app.js", "*", "gzipped-js", "gzip", "javascript"},
		{"/assets/app.js", "gzip;q=0", "plain-js", "", "javascript"},
		{"/assets/app.js", "gzip; q=0.000, *", "plain-js", "", "javascript"},
		{"/assets/app.js", "*;q=0", "plain-js", "", "javascript"},
		{"/assets/app.js", "br", "plain-js", "", "javascript"},
		{"/assets/app.css", "gzip", "plain-css", "", "text/css"}, // 沒有 .gz
		{"/assets/sub/x.js", "gzip", "x", "", "javascript"},
	} {
		w := do(http.MethodGet, c.path, c.accept)
		h := w.Header()
		if w.Code != 200 || w.Body.String() != c.body || h.Get("Content-Encoding") != c.encoding ||
			!strings.Contains(h.Get("Content-Type"), c.ctype) || h.Get("Cache-Control") != immutable || h.Get("Vary") != "Accept-Encoding" {
			t.Errorf("%s [%s]: %d %q %v", c.path, c.accept, w.Code, w.Body.String(), h)
		}
		if head := do(http.MethodHead, c.path, c.accept); head.Code != 200 || head.Header().Get("Content-Encoding") != c.encoding {
			t.Errorf("HEAD %s [%s]: %d %v", c.path, c.accept, head.Code, head.Header())
		}
	}

	for _, path := range []string{
		"/assets/missing.js", "/assets/", "/assets/sub", "/assets/sub/",
		"/assets/../secret.txt", "/assets/%2e%2e/secret.txt", "/assets/..%2fsecret.txt",
		"/assets/sub/../../secret.txt", "/assets/..%5csecret.txt", "/assets/app.js%00",
	} {
		w := do(http.MethodGet, path, "gzip")
		if w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") == immutable ||
			strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "index") || strings.Contains(w.Body.String(), "app.js") {
			t.Errorf("%s: %d %q %v", path, w.Code, w.Body.String(), w.Header())
		}
	}

	if w := do(http.MethodGet, "/tasks/abc", ""); w.Code != 200 || w.Body.String() != "<html>index</html>" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("SPA fallback: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	if w := do(http.MethodGet, "/favicon.svg", ""); w.Code != 200 || w.Body.String() != "<svg/>" || !strings.Contains(w.Header().Get("Content-Type"), "image/svg+xml") {
		t.Errorf("favicon: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
}
