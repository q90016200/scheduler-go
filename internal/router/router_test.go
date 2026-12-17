package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// 回歸：gin 遇到路由衝突會在註冊時 panic，新增 /:id/run/:batch_id 後要確認整組路由仍能註冊，
// 且該路徑確實被路由到 handler（而不是 NoRoute）。
// handler 依賴 services，這裡傳 nil 會在 handler 內 panic；用 gin.Recovery 接住，
// 只要不是 NoRoute 的 404「not found」就代表路由命中。
func TestSetupRouterRoutesRunBatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gin.Recovery())
	SetupRouter(r, nil, nil)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/tasks/x/run/y", nil))

	if w.Code == http.StatusNotFound && strings.Contains(w.Body.String(), "not found") {
		t.Fatalf("GET /api/tasks/x/run/y fell through to NoRoute: %s", w.Body.String())
	}
}

// 沒登入時受保護的 API 要回 401；公開註冊已移除
func TestSetupRouterRequiresAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gin.Recovery())
	SetupRouter(r, nil, nil)

	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/api/tasks/", http.StatusUnauthorized},
		{http.MethodGet, "/api/users/", http.StatusUnauthorized},
		{http.MethodGet, "/api/auth/me", http.StatusUnauthorized},
		{http.MethodPost, "/api/auth/register", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

// 跨站的寫入請求要被擋（CSRF）
func TestSetupRouterBlocksCrossSite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gin.Recovery())
	SetupRouter(r, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{}`))
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("got %d want 403", w.Code)
	}
}
