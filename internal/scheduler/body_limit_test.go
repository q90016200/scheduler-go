package scheduler

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/ssrf"
)

func TestDoHTTPAttemptBodyLimit(t *testing.T) {
	t.Cleanup(func() { _ = ssrf.SetAllowlist(nil) })
	if err := ssrf.SetAllowlist([]string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("a"), maxResponseBodyBytes+1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gzip" { // 傳輸量很小、解壓後超過上限
			w.Header().Set("Content-Encoding", "gzip")
			zw := gzip.NewWriter(w)
			_, _ = zw.Write(big)
			_ = zw.Close()
			return
		}
		_, _ = w.Write(big)
	}))
	defer srv.Close()

	cs := newTestScheduler()
	cs.restyClient = newSSRFGuardedRestyClient()
	for _, tc := range []struct {
		path    string
		headers map[string]string
	}{
		{"/plain", nil},
		{"/gzip", nil}, // transport 自動解壓
		{"/gzip", map[string]string{"Accept-Encoding": "gzip"}}, // resty 自己解壓
	} {
		task := &models.Task{Type: "http", Method: "GET", Endpoint: srv.URL + tc.path}
		status, _, errMsg, retryable := cs.doHTTPAttempt(context.Background(), task, tc.headers)
		if status != models.EXEC_STATUS_FAILED || retryable || !strings.Contains(errMsg, "上限") {
			t.Errorf("%s %v: status=%s retryable=%v err=%q", tc.path, tc.headers, status, retryable, errMsg)
		}
	}
}
