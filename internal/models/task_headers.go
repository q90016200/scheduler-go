package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// HeaderMask API 回應裡 headers 的值一律換成這個（多半是 token）。
// 修改任務時送回這個值 = 沿用 DB 裡的舊值；新建任務不能用
const HeaderMask = "******"

// MarshalJSON 所有輸出 Task 的地方（任務 API、執行紀錄 Preload 的 Task）都經過這裡，headers 的值不會離開伺服器
func (t Task) MarshalJSON() ([]byte, error) {
	type plain Task // 去掉方法，避免遞迴
	p := plain(t)
	p.Headers = MaskHeaders(t.Headers)
	return json.Marshal(p)
}

// MaskHeaders 保留 key、值換成 HeaderMask；壞掉的 JSON 回 "{}"（寧可不顯示也不外洩）
func MaskHeaders(headers string) string {
	var m map[string]string
	if json.Unmarshal([]byte(headers), &m) != nil {
		return "{}"
	}
	for k := range m {
		m[k] = HeaderMask
	}
	out, _ := json.Marshal(m)
	return string(out)
}

// RestoreHeaders 把 input 裡值為 HeaderMask 的 header 換回 old 的值。old 為空（新建任務）或沒有這個 key 時回錯
func RestoreHeaders(input, old string) (string, error) {
	var in map[string]string
	if input == "" {
		return input, nil
	}
	// 執行時解析不了會整包忽略，任務就默默不帶 token，所以存檔時擋
	if json.Unmarshal([]byte(input), &in) != nil {
		return "", errors.New(`headers 必須是 {"名稱": "值"} 格式，值要用字串`)
	}
	var prev map[string]string
	_ = json.Unmarshal([]byte(old), &prev)
	changed := false
	for k, v := range in {
		if v != HeaderMask {
			continue
		}
		pv, ok := prev[k]
		if !ok {
			return "", fmt.Errorf("header %q 的值不能是 %s，請填入實際的值", k, HeaderMask)
		}
		in[k] = pv
		changed = true
	}
	if !changed {
		return input, nil
	}
	out, _ := json.Marshal(in)
	return string(out), nil
}

// CheckHeaders 送不出去的 header 存檔時就擋，不要等執行才失敗。http 依標準；gRPC metadata 的名稱與值限制更嚴
func CheckHeaders(taskType string, headers map[string]string) error {
	seen := map[string]bool{}
	for k, v := range headers {
		lower := strings.ToLower(k)
		if seen[lower] { // 大小寫不同仍是同一個 header，只會送出其中一個
			return fmt.Errorf("header %q 重複了（大小寫視為相同）", k)
		}
		seen[lower] = true
		nameOK, valueOK := httpguts.ValidHeaderFieldName(k), httpguts.ValidHeaderFieldValue(v)
		if taskType == "rpc" {
			nameOK = k != "" && strings.Trim(lower, "abcdefghijklmnopqrstuvwxyz0123456789-_.") == ""
			valueOK = strings.HasSuffix(lower, "-bin") || !strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r > '~' })
		}
		if !nameOK {
			return fmt.Errorf("header 名稱 %q 不合法：只能用英文、數字和 - _ 等符號，不能有空白或中文", k)
		}
		if !valueOK {
			return fmt.Errorf("header %q 的值不合法：不能有換行等控制字元（RPC 只能用英文、數字和符號）", k)
		}
	}
	return nil
}

// CheckHostHeader http 任務不能自訂 Host：它會改變實際送達的網站，但允許清單與 sameTarget 只看網址，
// 放行等於能把別人藏起來的 token 轉走。存檔時與送出前都要檢查（DB 裡可能有舊資料）
func CheckHostHeader(headers map[string]string) error {
	for k := range headers {
		if strings.EqualFold(strings.TrimSpace(k), "Host") {
			return errors.New("不能自訂 Host header，請把主機名稱直接寫在 endpoint")
		}
	}
	return nil
}
