package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// 沒登入時受保護的 API 要回 401（而不是落到 NoRoute 404）；公開註冊已移除。
// 也是路由衝突的回歸：gin 遇到衝突會在註冊時 panic，/:id/run/:batch_id、靜態路徑要和 /:id 系列共存且都命中 handler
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
		{http.MethodGet, "/api/tasks/x/run/y", http.StatusUnauthorized},
		{http.MethodPost, "/api/tasks/cron/preview", http.StatusUnauthorized},
		{http.MethodGet, "/api/tasks/runs/active", http.StatusUnauthorized},
		{http.MethodPost, "/api/tasks/x/run", http.StatusUnauthorized},
		{http.MethodPost, "/api/allowed-targets/check", http.StatusUnauthorized},
		{http.MethodGet, "/api/users/invites", http.StatusUnauthorized},
		{http.MethodDelete, "/api/users/invites/bob", http.StatusUnauthorized},
		{http.MethodGet, "/api/users/abc", http.StatusUnauthorized},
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
