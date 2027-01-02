package router

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pquerna/otp/totp"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/scheduler"
)

func (c *client) login(pw string, want int) map[string]any {
	c.t.Helper()
	return c.do("POST", "/auth/login", `{"user_name":"boss","password":"`+pw+`"}`, want)
}

// code base 那一格往前後移 step 格的驗證碼（每格只能用一次，伺服器允許 ±1 格）。
// base 固定不變：每次都用 time.Now() 的話，CI 慢到跨格時「用過的碼」會變成沒用過的，測試就時好時壞
func code(secret string, base time.Time, step int) string {
	s, _ := totp.GenerateCode(secret, base.Add(time.Duration(step)*30*time.Second))
	return s
}

// 登入、2FA、邀請、權限走真的路由與 PostgreSQL。步驟有先後，所以是一條龍
func TestAuthFlow(t *testing.T) {
	db := flowDB(t)
	// newApp 重建服務等於清空記憶體裡的失敗次數
	newApp := func() (*app.AppServices, http.Handler) {
		s := app.NewAppServices(db, scheduler.NewCronScheduler(db))
		return s, SetupRouter(gin.New(), s, db)
	}
	svc, h := newApp()
	if _, err := svc.UserService.CreateUser(models.CreateUserReq{UserName: "boss", Password: testPW, IsAdmin: true}); err != nil {
		t.Fatal(err)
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
	// 綁定用前一格的碼，要立刻送出；之後用 0、+1 格，有 30 秒以上的餘裕
	if left := 30 - time.Now().Unix()%30; left < 2 {
		time.Sleep(time.Duration(left) * time.Second)
	}
	base := time.Now()
	recovery, _ := boss.do("POST", "/auth/mfa/enroll/confirm", `{"code":"`+code(secret, base, -1)+`"}`, 200)["recovery_codes"].([]any)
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
	b2.do("POST", "/auth/mfa/verify", `{"code":"`+code(secret, base, -1)+`"}`, 400)
	b2.do("POST", "/auth/mfa/verify", `{"code":"`+code(secret, base, 0)+`"}`, 200)
	b2.do("GET", "/users/", "", 200)
	rc := `{"code":"` + strings.ToUpper(recovery[0].(string)) + `"}`
	b3 := &client{t: t, h: h}
	b3.login(testPW, 200)
	b3.do("POST", "/auth/mfa/verify", rc, 200)
	b4 := &client{t: t, h: h}
	b4.login(testPW, 200)
	b4.do("POST", "/auth/mfa/verify", rc, 400)

	// 重新產生備用碼要密碼 + 驗證碼
	boss.do("POST", "/auth/mfa/recovery-codes", `{"password":"wrong","code":"`+code(secret, base, 1)+`"}`, 400)
	boss.do("POST", "/auth/mfa/recovery-codes", `{"password":"`+testPW+`","code":"`+code(secret, base, 1)+`"}`, 200)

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
	amy.do("POST", "/auth/mfa/enroll/confirm", `{"code":"`+code(s2, time.Now(), 0)+`"}`, 200)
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
