package scheduler

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/q90016200/scheduler-go/internal/models"
)

// minRedactLen 比這短的 header 值不遮，避免誤換到一般文字
const minRedactLen = 8

// plainHeaders 不會放密鑰的常見 header，值（如 application/json）常出現在正常回應裡，不遮
var plainHeaders = map[string]bool{
	"accept": true, "accept-charset": true, "accept-encoding": true, "accept-language": true,
	"cache-control": true, "content-encoding": true, "content-language": true, "content-type": true,
	"host": true, "origin": true, "referer": true, "user-agent": true,
}

// headerRedactor 回傳一個把 header 值換成 [已遮住:<名稱>] 的函式，用在寫執行紀錄與發通知之前：
// 目標可能把收到的 header 原樣回傳（httpbin /headers、除錯頁）。
// ponytail: 只比對原文與 JSON 跳脫後的樣子，值被 base64、切開或改大小寫就抓不到
func headerRedactor(headers map[string]string) func(string) string {
	type pair struct{ secret, label string }
	var pairs []pair
	for k, v := range headers {
		if plainHeaders[strings.ToLower(k)] {
			continue
		}
		label := "[已遮住:" + k + "]"
		v = strings.TrimSpace(v)
		secrets := []string{v}
		// "Bearer xxx"：對方可能只回傳 xxx
		if _, cred, ok := strings.Cut(v, " "); ok {
			secrets = append(secrets, strings.TrimSpace(cred))
		}
		for _, s := range secrets {
			if len(s) < minRedactLen {
				continue
			}
			pairs = append(pairs, pair{s, label})
			quoted, _ := json.Marshal(s)
			if esc := string(quoted[1 : len(quoted)-1]); esc != s {
				pairs = append(pairs, pair{esc, label})
			}
		}
	}
	// 長的先換，避免短值先換掉長值的一部分、留下剩餘片段；同長度比字串，結果才固定
	slices.SortFunc(pairs, func(a, b pair) int {
		if d := len(b.secret) - len(a.secret); d != 0 {
			return d
		}
		return strings.Compare(a.secret+a.label, b.secret+b.label)
	})
	args := make([]string, 0, len(pairs)*2)
	for _, p := range pairs {
		args = append(args, p.secret, p.label)
	}
	return strings.NewReplacer(args...).Replace
}

// redactedAttempt 包住單次嘗試，讓 output 與 errMsg 離開前（寫紀錄、發通知）就先遮過
func redactedAttempt(attempt attempter, headers map[string]string) func(*CronScheduler, context.Context, *models.Task) (string, string, string, bool) {
	redact := headerRedactor(headers)
	return func(cs *CronScheduler, ctx context.Context, task *models.Task) (string, string, string, bool) {
		status, output, errMsg, retryable := attempt(cs, ctx, task, headers)
		return status, redact(output), redact(errMsg), retryable
	}
}
