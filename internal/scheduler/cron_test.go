package scheduler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/q90016200/scheduler-go/internal/ssrf"
	"google.golang.org/grpc/connectivity"
)

// 回歸：目標被移出允許清單後，下一次請求要被擋。曾經因為 HTTP keep-alive 沿用舊連線（不再撥號 = 不再檢查）而繼續成功
func TestSSRFGuardedRestyClientRechecksAfterAllowlistChange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	t.Cleanup(func() { _ = ssrf.SetAllowlist(nil) })

	client := newSSRFGuardedRestyClient()
	if err := ssrf.SetAllowlist([]string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.R().Get(srv.URL); err != nil {
		t.Fatalf("在清單上應該成功：%v", err)
	}
	if err := ssrf.SetAllowlist(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := client.R().Get(srv.URL); err == nil {
		t.Fatal("移出清單後應該被擋")
	}
}

// gRPC 快取連線：允許清單改過之後要丟掉舊連線重連
func TestRPCConnDroppedAfterAllowlistChange(t *testing.T) {
	cs := newTestScheduler()
	t.Cleanup(func() { _ = ssrf.SetAllowlist(nil) })
	c1, err := cs.rpcConn("127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	if err := ssrf.SetAllowlist([]string{"10.0.0.0/8"}); err != nil {
		t.Fatal(err)
	}
	c2, err := cs.rpcConn("127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	if c1 == c2 || c1.GetState() != connectivity.Shutdown {
		t.Fatal("清單改過後應該換新連線、舊的要關掉")
	}
}

// 回歸：resty client 不得設定 http.Client.Timeout，否則會在 task.TimeoutSeconds 之前截斷長任務
func TestSSRFGuardedRestyClientHasNoClientTimeout(t *testing.T) {
	client := newSSRFGuardedRestyClient()
	if got := client.GetClient().Timeout; got != 0 {
		t.Fatalf("http.Client.Timeout = %v, want 0 (timeout must come from per-attempt context)", got)
	}
}

// gRPC 連線快取：同 endpoint 重複取得同一條 conn；Stop 後 conn 關閉且不再建立新連線
func TestRPCConnCacheAndClose(t *testing.T) {
	cs := newTestScheduler()

	c1, err := cs.rpcConn("127.0.0.1:1")
	if err != nil {
		t.Fatalf("rpcConn: %v", err)
	}
	c2, err := cs.rpcConn("127.0.0.1:1")
	if err != nil {
		t.Fatalf("rpcConn: %v", err)
	}
	if c1 != c2 {
		t.Fatal("same endpoint should return the cached conn")
	}
	if other, _ := cs.rpcConn("127.0.0.1:2"); other == c1 {
		t.Fatal("different endpoint should get its own conn")
	}

	cs.StopCronScheduler()

	if got := c1.GetState(); got != connectivity.Shutdown {
		t.Fatalf("conn state after Stop = %v, want Shutdown", got)
	}
	if _, err := cs.rpcConn("127.0.0.1:1"); err == nil {
		t.Fatal("rpcConn after Stop should return an error")
	}
}

func TestNextRuns(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 2, 30, 0, time.UTC)
	got, err := NextRuns("*/5 * * * *", from, 5)
	if err != nil || len(got) != 5 {
		t.Fatalf("got %v, %v", got, err)
	}
	if want := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC).Unix(); got[0] != want {
		t.Errorf("first = %d, want %d", got[0], want)
	}
	if got[4]-got[0] != 4*300 {
		t.Errorf("not 5 minutes apart: %v", got)
	}
	// CRON_TZ：台北 09:00 = UTC 01:00
	got, err = NextRuns("CRON_TZ=Asia/Taipei 0 9 * * *", from, 1)
	if err != nil || got[0] != time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC).Unix() {
		t.Errorf("CRON_TZ: got %v, %v", got, err)
	}
	if _, err := NextRuns("not a cron", from, 5); err == nil {
		t.Error("invalid schedule should error")
	}
	// 永遠不會觸發的日期：不能無窮迴圈
	if got, err := NextRuns("0 0 31 2 *", from, 5); err != nil || len(got) != 0 {
		t.Errorf("never-firing: got %v, %v", got, err)
	}
}
