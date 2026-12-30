package services

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/q90016200/scheduler-go/internal/models"
)

var signPlaceholder = regexp.MustCompile(`\{\{[^}]*\}\}`)

var signColumns = []string{"sign_secret", "sign_template", "sign_algorithm", "sign_encoding", "sign_headers"}

// prepareSign 把請求裡的簽名設定轉成要存的樣子：密鑰 ****** 沿用舊密文、空字串 = 關閉、其他加密。
// 有密鑰時順便擋掉打錯的代號與沒帶 {{signature}} 的設定（不然要等對方回 401 才發現）
func prepareSign(in models.SignConfig, oldSecret string) (models.SignConfig, error) {
	if in.Algorithm == "" {
		in.Algorithm = "sha256"
	}
	if in.Encoding == "" {
		in.Encoding = "hex"
	}
	if in.Secret == "" {
		return in, nil
	}

	headers := models.ParseSignHeaders(in.Headers)
	if err := models.CheckHostHeader(headers); err != nil {
		return in, badInput{err}
	}
	hasSignature := false
	texts := []string{in.Template}
	for k, v := range headers {
		if strings.TrimSpace(k) == "" {
			return in, badInput{errors.New("簽名 header 的名稱不能空白")}
		}
		hasSignature = hasSignature || strings.Contains(v, "{{signature}}")
		texts = append(texts, v)
	}
	if in.Template == "" || !hasSignature {
		return in, badInput{errors.New("簽名要填「簽名內容」，且至少一個 header 的值含 {{signature}}")}
	}
	if strings.Contains(in.Template, "{{signature}}") {
		return in, badInput{errors.New("簽名內容不能包含 {{signature}}")}
	}
	for _, text := range texts {
		for _, p := range signPlaceholder.FindAllString(text, -1) {
			switch p {
			case "{{timestamp}}", "{{method}}", "{{path}}", "{{body}}", "{{signature}}":
			default:
				return in, badInput{fmt.Errorf("不認得的代號 %s", p)}
			}
		}
	}

	if in.Secret == models.HeaderMask {
		if oldSecret == "" {
			return in, badInput{errors.New("簽名密鑰請填入實際的值")}
		}
		in.Secret = oldSecret
		return in, nil
	}
	enc, err := models.EncryptSignSecret(in.Secret)
	in.Secret = enc
	return in, err
}

// taskSign 決定任務要存的簽名設定。old 是 DB 現值（新建時為零值）；targetChanged 時舊密鑰一律不沿用，
// 理由同 headers：不知道密鑰的人不能把簽好的請求轉到自己的機器
func taskSign(mode string, in *models.SignConfig, oldMode string, old models.SignConfig, targetChanged bool) (string, models.SignConfig, error) {
	if mode == "" {
		mode = oldMode
	}
	if mode == "" {
		mode = models.SIGN_MODE_GROUP
	}
	if targetChanged {
		old.Secret = ""
	}
	// 非 custom 不需要任務自己的密鑰，清掉
	if mode != models.SIGN_MODE_CUSTOM {
		return mode, models.SignConfig{}, nil
	}
	sign := old
	if in != nil {
		var err error
		if sign, err = prepareSign(*in, old.Secret); err != nil {
			return mode, sign, err
		}
	}
	if sign.Secret == "" {
		return mode, sign, badInput{errors.New("簽名選「自己設」要填密鑰（換了目標要重填）")}
	}
	return mode, sign, nil
}
