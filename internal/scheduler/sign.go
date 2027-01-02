package scheduler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/q90016200/scheduler-go/internal/models"
)

// signConfig 任務這次要用的簽名設定，nil = 不簽名。群組設定每次執行都重讀，改密鑰不用重新註冊任務
func (cs *CronScheduler) signConfig(ctx context.Context, task *models.Task) (*models.SignConfig, error) {
	if task.Type != "http" {
		return nil, nil
	}
	cfg := task.Sign
	switch task.SignMode {
	case models.SIGN_MODE_NONE:
		return nil, nil
	case models.SIGN_MODE_CUSTOM:
	default:
		if task.GroupID == nil || cs.db == nil {
			return nil, nil
		}
		var group models.TaskGroup
		if err := cs.db.WithContext(ctx).First(&group, "id = ?", *task.GroupID).Error; err != nil {
			return nil, err
		}
		cfg = group.Sign
	}
	if cfg.Secret == "" {
		return nil, nil
	}
	secret, err := models.DecryptSignSecret(cfg.Secret)
	if err != nil {
		return nil, fmt.Errorf("簽名密鑰解不開（APP_SECRET 換過就要重填）: %w", err)
	}
	cfg.Secret = secret
	return &cfg, nil
}

// signHeaders 依設定算出這次嘗試要帶的 header。代號：{{timestamp}}（unix 秒）、{{method}}、
// {{path}}（含 query）、{{body}}（GET 沒有 body），以及只能用在 header 的 {{signature}}。
// cfg.Secret 須為明文。secret 回傳的是含簽名的 header（寫紀錄前要遮掉）
func signHeaders(cfg *models.SignConfig, task *models.Task, parsed map[string]string, now time.Time) (all, secret map[string]string, err error) {
	u, err := url.Parse(task.Endpoint)
	if err != nil {
		return nil, nil, err
	}
	body := task.Payload
	if task.Method == "GET" {
		body = ""
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	pairs := []string{"{{timestamp}}", strconv.FormatInt(now.Unix(), 10), "{{method}}", task.Method, "{{path}}", path, "{{body}}", body}

	var newHash func() hash.Hash = sha256.New
	if cfg.Algorithm == "sha512" {
		newHash = sha512.New
	}
	mac := hmac.New(newHash, []byte(cfg.Secret))
	mac.Write([]byte(strings.NewReplacer(pairs...).Replace(cfg.Template)))
	var signature string
	if cfg.Encoding == "base64" {
		signature = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	} else {
		signature = hex.EncodeToString(mac.Sum(nil))
	}
	render := strings.NewReplacer(append(pairs, "{{signature}}", signature)...)

	all, secret = maps.Clone(parsed), map[string]string{}
	if all == nil {
		all = map[string]string{}
	}
	for k, v := range models.ParseSignHeaders(cfg.Headers) {
		maps.DeleteFunc(all, func(old, _ string) bool { return strings.EqualFold(old, k) }) // 簽名 header 蓋過同名的自訂 header
		all[k] = render.Replace(v)
		if strings.Contains(v, "{{signature}}") {
			secret[k] = all[k]
		}
	}
	return all, secret, nil
}

// signedAttempt 包住單次嘗試：每次（含重試）重算簽名，timestamp 才不會過期；
// output 與 errMsg 離開前（寫紀錄、發通知）先遮掉 header 值
func signedAttempt(attempt attempter, headers map[string]string) func(*CronScheduler, context.Context, *models.Task) (string, string, string, bool) {
	return func(cs *CronScheduler, ctx context.Context, task *models.Task) (string, string, string, bool) {
		cfg, err := cs.signConfig(ctx, task)
		if err != nil { // 寧可失敗也不送出沒簽名的請求
			return models.EXEC_STATUS_FAILED, "", "簽名失敗: " + err.Error(), true
		}
		all, secret := headers, map[string]string{}
		if cfg != nil {
			if all, secret, err = signHeaders(cfg, task, headers, time.Now()); err != nil {
				return models.EXEC_STATUS_FAILED, "", "簽名失敗: " + err.Error(), false
			}
		}
		status, output, errMsg, retryable := attempt(cs, ctx, task, all)
		maps.Copy(secret, headers)
		redact := headerRedactor(secret)
		return status, redact(output), redact(errMsg), retryable
	}
}
