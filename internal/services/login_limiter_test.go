package services

import (
	"testing"
	"time"
)

func locked(l *loginLimiter, key string) bool {
	release, ok := l.begin(key)
	if ok {
		release()
	}
	return !ok
}

// 回歸：同時送出的請求也只能猜 maxLoginFailures 次，不能在第一次失敗記下來之前全部通過
func TestLoginLimiterConcurrentAttempts(t *testing.T) {
	l := newLoginLimiter()
	var releases []func()
	for range 60 {
		if release, ok := l.begin("a"); ok {
			releases = append(releases, release)
		}
	}
	if len(releases) != maxLoginFailures {
		t.Fatalf("同時放行 %d 次，要 %d", len(releases), maxLoginFailures)
	}
	l.fail("other") // 觸發 prune，進行中的不能被清掉
	if !locked(l, "a") {
		t.Fatal("名額還占著就又放行")
	}
	for _, release := range releases {
		release()
	}
	if _, ok := l.entries["a"]; ok {
		t.Fatal("都沒失敗就不該留下紀錄")
	}
}

func TestLoginLimiter(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newLoginLimiter()
	l.now = func() time.Time { return now }

	for i := 0; i < maxLoginFailures-1; i++ {
		if l.fail("alice|1.1.1.1") {
			t.Fatal("還沒到次數就回報鎖定")
		}
	}
	if locked(l, "alice|1.1.1.1") {
		t.Fatal("鎖太早")
	}
	// 回傳 true 只在「這次剛鎖」，安全通知靠它只發一次
	if !l.fail("alice|1.1.1.1") {
		t.Fatal("第 5 次失敗應回報剛鎖定")
	}
	if !locked(l, "alice|1.1.1.1") {
		t.Fatal("第 5 次失敗後應該鎖住")
	}
	// 鎖的是「帳號 + IP」：別的 IP 上的同一個帳號不受影響
	if locked(l, "alice|2.2.2.2") {
		t.Fatal("別的 IP 不該被鎖")
	}
	now = now.Add(loginLockFor + time.Second)
	if locked(l, "alice|1.1.1.1") {
		t.Fatal("鎖定時間過了應該解鎖")
	}
	// 成功登入清空失敗次數
	l.fail("bob|1.1.1.1")
	l.reset("bob|1.1.1.1")
	if _, ok := l.entries["bob|1.1.1.1"]; ok {
		t.Fatal("reset 後應該沒有紀錄")
	}
}
