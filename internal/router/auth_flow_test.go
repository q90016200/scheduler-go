package router

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pquerna/otp/totp"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/scheduler"
	"github.com/q90016200/scheduler-go/internal/testpg"
	applog "github.com/q90016200/scheduler-go/pkg/logger"
	"github.com/sirupsen/logrus"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const testPW = "Abcdef123456!"

// client 一個瀏覽器：記住 session cookie
type client struct {
	t      *testing.T
	h      http.Handler
	cookie string
}

// do 送請求、檢查狀態碼，回傳 data
func (c *client) do(method, path, body string, want int) map[string]any {
	c.t.Helper()
	req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
	if c.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "session", Value: c.cookie})
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	for _, ck := range w.Result().Cookies() {
		if ck.Name == "session" {
			c.cookie = ck.Value
			if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode {
				c.t.Errorf("cookie 屬性不對：%+v", ck)
			}
		}
	}
	if w.Code != want {
		c.t.Fatalf("%s %s：得到 %d，要 %d：%s", method, path, w.Code, want, w.Body)
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	var data map[string]any
	_ = json.Unmarshal(env.Data, &data) // 陣列就是 nil，用不到
	return data
}

func (c *client) login(pw string, want int) map[string]any {
	c.t.Helper()
	return c.do("POST", "/auth/login", `{"user_name":"boss","password":"`+pw+`"}`, want)
}

// code 這個時間點的驗證碼；step 往前後移幾格（每格只能用一次，允許 ±1）
func code(secret string, step int) string {
	s, _ := totp.GenerateCode(secret, time.Now().Add(time.Duration(step)*30*time.Second))
	return s
}

// 登入、2FA、邀請、權限走真的路由與 PostgreSQL。步驟有先後，所以是一條龍
func TestAuthFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldCfg, oldLog := config.AppConfig, applog.Log
	t.Cleanup(func() { config.AppConfig, applog.Log = oldCfg, oldLog })
	config.AppConfig = config.Config{AppSecret: "0123456789abcdef0123456789abcdef", SessionMaxAgeSeconds: 3600}
	applog.Log = logrus.New()
	applog.Log.SetOutput(io.Discard)
	db, err := gorm.Open(postgres.Open(testpg.DSN(t)), &gorm.Config{TranslateError: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Session{}, &models.UserTOTP{}, &models.RecoveryCode{}, &models.AllowedTarget{},
		&models.UserInvite{}, &models.Passkey{}, &models.Task{}, &models.TaskGroup{}, &models.TaskExecutionLog{}); err != nil {
		t.Fatal(err)
	}
	// newApp 重建服務等於清空記憶體裡的失敗次數
	newApp := func() (*app.AppServices, http.Handler) {
		s := app.NewAppServices(db, scheduler.NewCronScheduler(db))
		return s, SetupRouter(gin.New(), s, db)
	}
	svc, h := newApp()
	if _, err := svc.UserService.CreateUser(models.CreateUserReq{UserName: "boss", Password: testPW, IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
	// waitStep 離換格太近就等一下，免得產生驗證碼與驗證落在不同格
	if left := 30 - time.Now().Unix()%30; left < 8 {
		time.Sleep(time.Duration(left) * time.Second)
	}

	boss := &client{t: t, h: h}
	boss.login("wrong", 401)
	boss.do("GET", "/auth/me", "", 401)

	// 第一次登入：只能去綁定，不能用一般 API
	if got := boss.login(testPW, 200)["mfa_state"]; got != models.MFA_NEED_ENROLL {
		t.Fatalf("mfa_state = %v", got)
	}
	stale := &client{t: t, h: h} // 綁定前就用密碼登入、留著不用的 session
	stale.login(testPW, 200)
	boss.do("GET", "/tasks/", "", 401)
	boss.do("POST", "/auth/mfa/verify", `{"code":"123456"}`, 409)
	secret, _ := boss.do("POST", "/auth/mfa/enroll/start", "{}", 200)["secret"].(string)
	boss.do("POST", "/auth/mfa/enroll/confirm", `{"code":"abc"}`, 400)
	half := boss.cookie
	recovery, _ := boss.do("POST", "/auth/mfa/enroll/confirm", `{"code":"`+code(secret, -1)+`"}`, 200)["recovery_codes"].([]any)
	if len(recovery) != 10 || boss.cookie == half {
		t.Fatalf("備用碼 %d 組；session id 有換=%v", len(recovery), boss.cookie != half)
	}
	boss.do("GET", "/tasks/", "", 200)
	(&client{t: t, h: h, cookie: half}).do("GET", "/auth/me", "", 401)
	stale.do("POST", "/auth/mfa/enroll/start", "{}", 401) // 不能拿來蓋掉剛綁好的驗證器

	// 第二台：要輸入驗證碼；用過的碼不能再用；備用碼只能用一次
	b2 := &client{t: t, h: h}
	if got := b2.login(testPW, 200)["mfa_state"]; got != models.MFA_NEED_VERIFY {
		t.Fatalf("mfa_state = %v", got)
	}
	b2.do("GET", "/tasks/", "", 401)
	b2.do("POST", "/auth/mfa/enroll/start", "{}", 409)
	b2.do("POST", "/auth/mfa/verify", `{"code":"`+code(secret, -1)+`"}`, 400)
	b2.do("POST", "/auth/mfa/verify", `{"code":"`+code(secret, 0)+`"}`, 200)
	b2.do("GET", "/users/", "", 200)
	rc := `{"code":"` + strings.ToUpper(recovery[0].(string)) + `"}`
	b3 := &client{t: t, h: h}
	b3.login(testPW, 200)
	b3.do("POST", "/auth/mfa/verify", rc, 200)
	b4 := &client{t: t, h: h}
	b4.login(testPW, 200)
	b4.do("POST", "/auth/mfa/verify", rc, 400)

	// 重新產生備用碼要密碼 + 驗證碼
	boss.do("POST", "/auth/mfa/recovery-codes", `{"password":"wrong","code":"`+code(secret, 1)+`"}`, 400)
	boss.do("POST", "/auth/mfa/recovery-codes", `{"password":"`+testPW+`","code":"`+code(secret, 1)+`"}`, 200)

	// 改密碼：其他裝置登出，這台換新的 session 繼續用
	boss.do("PUT", "/auth/password", `{"old_password":"wrong","new_password":"`+testPW+`2"}`, 400)
	boss.do("PUT", "/auth/password", `{"old_password":"`+testPW+`","new_password":"`+testPW+`2"}`, 200)
	boss.do("GET", "/tasks/", "", 200)
	b2.do("GET", "/auth/me", "", 401)
	b4.do("POST", "/auth/mfa/verify", rc, 401)

	// 邀請：用一次就失效；新帳號不是管理員
	link, _ := boss.do("POST", "/users/invites", `{"user_name":"amy"}`, 200)["token"].(string)
	if link == "" {
		t.Fatal("邀請沒有回傳 token")
	}
	amy := &client{t: t, h: h}
	accept := `{"token":"` + link + `","password":"` + testPW + `"}`
	amy.do("POST", "/auth/invite/check", `{"token":"nope"}`, 404)
	amy.do("POST", "/auth/invite/check", `{"token":"`+link+`"}`, 200)
	amy.do("POST", "/auth/invite/accept", `{"token":"`+link+`","password":"short"}`, 400)
	if got := amy.do("POST", "/auth/invite/accept", accept, 200)["mfa_state"]; got != models.MFA_NEED_ENROLL {
		t.Fatalf("mfa_state = %v", got)
	}
	(&client{t: t, h: h}).do("POST", "/auth/invite/accept", accept, 404)
	s2, _ := amy.do("POST", "/auth/mfa/enroll/start", "{}", 200)["secret"].(string)
	amy.do("POST", "/auth/mfa/enroll/confirm", `{"code":"`+code(s2, 0)+`"}`, 200)
	amy.do("GET", "/tasks/", "", 200)
	amy.do("GET", "/users/", "", 403)
	amy.do("POST", "/allowed-targets/", `{"pattern":"1.1.1.1"}`, 403)
	boss.do("POST", "/users/invites", `{"user_name":"zoe"}`, 200)
	boss.do("DELETE", "/users/invites/zoe", "", 200)

	// 管理員重設 2FA：對方立刻登出；停用後不能登入
	var u models.User
	if err := db.First(&u, "user_name = 'amy'").Error; err != nil {
		t.Fatal(err)
	}
	boss.do("POST", "/users/"+u.ID+"/reset-mfa", "", 200)
	amy.do("GET", "/auth/me", "", 401)
	boss.do("PATCH", "/users/"+u.ID+"/status", `{"status":"disabled"}`, 200)
	amy.do("POST", "/auth/login", `{"user_name":"amy","password":"`+testPW+`"}`, 401)

	// 登出後 cookie 立刻失效
	old := boss.cookie
	boss.do("POST", "/auth/logout", "", 200)
	(&client{t: t, h: h, cookie: old}).do("GET", "/auth/me", "", 401)

	// 密碼對了不會清掉驗證碼的失敗次數：重新登入不能換到新的猜測額度
	_, h = newApp()
	guess := &client{t: t, h: h}
	for range 4 {
		guess.login(testPW+"2", 200)
		guess.do("POST", "/auth/mfa/verify", `{"code":"aaaaa-aaaaa"}`, 400)
	}
	guess.login(testPW+"2", 200)
	guess.do("POST", "/auth/mfa/verify", `{"code":"aaaaa-aaaaa"}`, 429)
	guess.login(testPW+"2", 429)
}
