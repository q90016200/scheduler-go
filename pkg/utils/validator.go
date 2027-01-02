package utils

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/robfig/cron/v3"
	"reflect"
	"strconv"
	"strings"
	"time"
)

var (
	MyValidator *validator.Validate
)

func init() {
	MyValidator = validator.New()
	// 錯誤回報用 json 欄位名（endpoint）而非 Go 欄位名（EndPoint），前端才能直接對應表單欄位
	MyValidator.RegisterTagNameFunc(func(f reflect.StructField) string {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			return f.Name
		}
		return name
	})
	// 自定义验证方法
	MyValidator.RegisterValidation("cron", checkCronExpr)
	MyValidator.RegisterValidation("cron_runs", checkCronRuns)
	MyValidator.RegisterValidation("status_codes", checkStatusCodes)
}

// checkStatusCodes 驗證成功狀態碼設定格式；用永遠不會命中的 0 呼叫 MatchStatusCode，逼它把每一段都解析過一遍
func checkStatusCodes(fl validator.FieldLevel) bool {
	_, err := MatchStatusCode(fl.Field().String(), 0)
	return err == nil
}

// MatchStatusCode 判斷 code 是否符合 spec；spec 為逗號分隔的三位數狀態碼（100-599）或類別（1xx-5xx），如 "200,201,3xx"
func MatchStatusCode(spec string, code int) (bool, error) {
	for _, part := range strings.Split(spec, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if len(p) == 3 && p[1:] == "xx" && p[0] >= '1' && p[0] <= '5' {
			if code/100 == int(p[0]-'0') {
				return true, nil
			}
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 100 || n > 599 {
			return false, fmt.Errorf("invalid status code %q", part)
		}
		if n == code {
			return true, nil
		}
	}
	return false, nil
}

// ParseCron 等同排程器用的 cron.ParseStandard，多擋一種會讓它 panic 的輸入：有時區但後面沒有空白（打到一半的 CRON_TZ=Asia/Tokyo）
func ParseCron(spec string) (cron.Schedule, error) {
	if (strings.HasPrefix(spec, "TZ=") || strings.HasPrefix(spec, "CRON_TZ=")) && !strings.Contains(spec, " ") {
		return nil, errors.New("時區後面要空一格再接 cron 表達式")
	}
	sched, err := cron.ParseStandard(spec)
	if err == nil {
		return sched, nil
	}
	// 原始訊息是英文的內部細節，常見的寫錯方式換成看得懂的說明
	if strings.Contains(err.Error(), "bad location") {
		return nil, errors.New("不認得的時區，要用 Asia/Taipei 這種寫法")
	}
	fields := strings.Fields(spec)
	if strings.Contains(spec, "TZ=") {
		fields = fields[1:]
	}
	if !strings.HasPrefix(strings.Join(fields, " "), "@") {
		if len(fields) != 5 {
			return nil, fmt.Errorf("要剛好 5 個欄位（分 時 日 月 週），現在有 %d 個", len(fields))
		}
		if strings.Contains(fields[4], "7") {
			return nil, errors.New("星期只能用 0-6，星期日是 0")
		}
	}
	return nil, fmt.Errorf("排程格式錯誤：%w", err)
}

// checkCronExpr 驗證欄位是否為合法的標準 cron 表達式（與 scheduler 實際使用的解析器一致）
func checkCronExpr(fl validator.FieldLevel) bool {
	_, err := ParseCron(fl.Field().String())
	return err == nil
}

// checkCronRuns 排除永遠不會執行的排程（如 2 月 30 日）；格式錯誤由 cron 標籤回報
func checkCronRuns(fl validator.FieldLevel) bool {
	sched, err := ParseCron(fl.Field().String())
	return err != nil || !sched.Next(time.Now()).IsZero()
}

// ValidateTaskMethod 依 Task.Type 檢查 Method 欄位：
// http 任務的 Method 必須是 HTTP 動詞；rpc 任務的 Method 視為 "package.Service/MethodName"，只要求非空。
// 註冊於 internal/models/validation.go，函式留在此處以避免 pkg/utils 依賴 internal/models。
func ValidateTaskMethod(sl validator.StructLevel) {
	current := sl.Current()
	taskType := current.FieldByName("Type").String()
	methodField := current.FieldByName("Method")
	method := methodField.String()

	switch strings.ToLower(taskType) {
	case "http":
		switch method {
		case "GET", "POST", "PUT", "DELETE", "PATCH":
		default:
			sl.ReportError(methodField.Interface(), "method", "Method", "oneof", "GET POST PUT DELETE PATCH")
		}
	case "rpc":
		if method == "" {
			sl.ReportError(methodField.Interface(), "method", "Method", "required", "")
			return
		}
		if _, _, err := SplitRpcMethod(method); err != nil {
			sl.ReportError(methodField.Interface(), "method", "Method", "rpc_method_format", "")
		}
	}
}

// SplitRpcMethod 將 "package.Service/MethodName"（允許帶前導 "/"）拆成 service 全名與方法名稱。
func SplitRpcMethod(method string) (serviceName string, methodName string, err error) {
	method = strings.TrimPrefix(method, "/")
	idx := strings.LastIndex(method, "/")
	if idx <= 0 || idx == len(method)-1 {
		return "", "", fmt.Errorf("method must be in the form \"package.Service/MethodName\", got %q", method)
	}
	return method[:idx], method[idx+1:], nil
}

// FormatValidationErrors 將 validator.ValidationErrors 轉成前端可逐欄位解析的結構化陣列
func FormatValidationErrors(err error) []gin.H {
	var out []gin.H
	if ve, ok := err.(validator.ValidationErrors); ok {
		for _, fe := range ve {
			out = append(out, gin.H{
				"field": fe.Field(),
				"tag":   fe.Tag(),
				"param": fe.Param(),
			})
		}
		return out
	}
	return []gin.H{{"error": err.Error()}}
}
