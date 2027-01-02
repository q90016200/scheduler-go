package router

import (
	"fmt"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/scheduler"
)

// 使用者管理走真的路由與 PostgreSQL；邀請與重設 2FA 在 TestAuthFlow
func TestUserFlow(t *testing.T) {
	db := flowDB(t)
	svc := app.NewAppServices(db, scheduler.NewCronScheduler(db))
	h := SetupRouter(gin.New(), svc, db)
	// session 發一個完整登入的 session 給已存在的使用者
	session := func(id string) *client {
		t.Helper()
		u, err := svc.UserService.GetUser(id)
		if err != nil {
			t.Fatal(err)
		}
		tok, err := svc.AuthService.CreateSession(u, models.MFA_OK, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return &client{t: t, h: h, cookie: tok}
	}
	root, err := svc.UserService.CreateUser(models.CreateUserReq{UserName: "boss", Password: testPW, IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	boss := session(root.ID)
	self := "/users/" + root.ID

	boss.do("POST", "/users/", `{"user_name":"amy","password":"short"}`, 400)
	amyData := boss.do("POST", "/users/", `{"user_name":"amy","password":"`+testPW+`"}`, 200)
	if _, leaked := amyData["password"]; leaked || amyData["is_admin"] != false || amyData["status"] != "enabled" {
		t.Errorf("新使用者 %v", amyData)
	}
	boss.do("POST", "/users/", `{"user_name":"amy","password":"`+testPW+`"}`, 409)
	if got := boss.do("GET", "/users/?name=AM", "", 200)["total"]; fmt.Sprint(got) != "1" {
		t.Errorf("篩選 total = %v", got)
	}
	amyPath := fmt.Sprint("/users/", amyData["id"])
	amy := session(amyData["id"].(string))

	// 不能鎖死自己，也不能拿掉最後一個管理員
	boss.do("PUT", self, `{"password":"`+testPW+`9"}`, 400)
	boss.do("PUT", self, `{"status":"disabled"}`, 400)
	boss.do("PATCH", self+"/status", `{"status":"disabled"}`, 400)
	boss.do("DELETE", self, "", 400)
	boss.do("PUT", self, `{"is_admin":false}`, 409)
	boss.do("GET", self, "", 200) // 409 之後仍是管理員

	// 一般使用者碰不到使用者管理；給了權限立刻生效，不用重新登入
	amy.do("PUT", amyPath, `{"is_admin":true}`, 403)
	boss.do("PUT", amyPath, `{"is_admin":true}`, 200)
	amy.do("GET", amyPath, "", 200)
	boss.do("PUT", amyPath, `{"is_admin":false}`, 200)
	amy.do("GET", amyPath, "", 403)
	amy.do("GET", "/tasks/", "", 200) // 改角色不會登出

	// 重設密碼、停用、刪除都讓對方立刻登出
	boss.do("PUT", amyPath, `{"password":"`+testPW+`2"}`, 200)
	amy.do("GET", "/auth/me", "", 401)
	amy.do("POST", "/auth/login", `{"user_name":"amy","password":"`+testPW+`"}`, 401)
	amy.do("POST", "/auth/login", `{"user_name":"amy","password":"`+testPW+`2"}`, 200)
	boss.do("PATCH", amyPath+"/status", `{"status":"disabled"}`, 200)
	amy.do("GET", "/auth/me", "", 401)
	boss.do("PATCH", amyPath+"/status", `{"status":"enabled"}`, 200)
	amy.do("GET", "/auth/me", "", 401) // 重新啟用不會讓舊的 session 復活
	amy = session(amyData["id"].(string))
	boss.do("DELETE", amyPath, "", 200)
	amy.do("GET", "/auth/me", "", 401)

	boss.do("GET", amyPath, "", 404)
	boss.do("PUT", amyPath, `{"is_admin":true}`, 404)
	boss.do("PATCH", amyPath+"/status", `{"status":"enabled"}`, 404)
	boss.do("DELETE", amyPath, "", 404)
}
