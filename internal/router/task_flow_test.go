package router

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/scheduler"
	"github.com/q90016200/scheduler-go/internal/ssrf"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
)

// 任務、群組、立即執行、紀錄與統計走真的路由與 PostgreSQL。子測試共用資料、有先後順序
func TestTaskFlow(t *testing.T) {
	db := flowDB(t)
	t.Cleanup(func() { _ = ssrf.SetAllowlist(nil) })
	cs := scheduler.NewCronScheduler(db)
	cs.StartScheduler() // 啟動後才有下次執行時間
	t.Cleanup(func() { cs.StopCronScheduler() })
	svc := app.NewAppServices(db, cs)
	h := SetupRouter(gin.New(), svc, db)
	// 登入流程在 TestAuthFlow 測，這裡直接發完整登入的 session
	as := func(t *testing.T, name string, admin bool) *client {
		u, err := svc.UserService.CreateUser(models.CreateUserReq{UserName: name, Password: testPW, IsAdmin: admin})
		if err != nil {
			t.Fatal(err)
		}
		tok, err := svc.AuthService.CreateSession(u, models.MFA_OK, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return &client{t: t, h: h, cookie: tok}
	}
	boss, amy := as(t, "boss", true), as(t, "amy", false)

	// 目標：/slow 卡住直到被取消，/fail 回 500，其餘回 200；記住最後收到的 token
	var token atomic.Value
	token.Store("")
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token.Store(r.Header.Get("X-Token"))
		switch r.URL.Path {
		case "/slow":
			<-r.Context().Done()
		case "/fail":
			w.WriteHeader(500)
		default:
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	t.Cleanup(target.Close)

	// body 任務的請求內容；extra 接在後面，同名欄位以後面為準
	body := func(name, endpoint, extra string) string {
		return fmt.Sprintf(`{"name":%q,"type":"http","method":"GET","schedule":"0 0 1 1 *","endpoint":%q%s}`, name, endpoint, extra)
	}
	// sub 子測試；失敗要記在子測試上
	sub := func(name string, f func(t *testing.T)) {
		ok := t.Run(name, func(t *testing.T) {
			boss.t, amy.t = t, t
			f(t)
		})
		boss.t, amy.t = t, t
		if !ok {
			t.FailNow() // 後面的步驟靠前面的資料，繼續跑只會洗版
		}
	}
	eq := func(t *testing.T, what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %v，要 %v", what, got, want)
		}
	}
	// waitBatch 等批次跑完，回傳最後的進度
	waitBatch := func(t *testing.T, taskID, batchID string) map[string]any {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if b := amy.do("GET", "/tasks/"+taskID+"/run/"+batchID, "", 200); b["running"] == false {
				return b
			}
		}
		t.Fatal("批次 10 秒還沒結束")
		return nil
	}

	var id string
	sub("允許目標", func(t *testing.T) {
		amy.do("POST", "/tasks/", body("x", target.URL, ""), 400) // 清單是空的，什麼都不能打
		eq(t, "allowed", amy.do("POST", "/allowed-targets/check", `{"type":"http","endpoint":"`+target.URL+`"}`, 200)["allowed"], false)
		boss.do("POST", "/allowed-targets/", `{"pattern":"http://127.0.0.1"}`, 400)
		boss.do("POST", "/allowed-targets/", `{"pattern":"127.0.0.1"}`, 200)
		boss.do("POST", "/allowed-targets/", `{"pattern":"127.0.0.1"}`, 409)
		eq(t, "allowed", amy.do("POST", "/allowed-targets/check", `{"type":"http","endpoint":"`+target.URL+`"}`, 200)["allowed"], true)
		amy.do("POST", "/tasks/", body("x", "http://169.254.169.254/", ""), 400)
	})

	sub("建立與驗證", func(t *testing.T) {
		for _, extra := range []string{
			`,"name":""`, `,"schedule":"bad"`, `,"schedule":"CRON_TZ=Asia/Taipei"`, `,"type":"ftp"`, `,"method":"FOO"`,
			`,"type":"rpc"`, // rpc 的 method 要是 pkg.Service/Method
			`,"retry_count":6`, `,"timeout_seconds":121`, `,"success_status_codes":"abc"`, `,"group_id":"none-such"`,
			`,"headers":"not json"`, `,"headers":"{\"A\":1}"`, `,"headers":"{\"Host\":\"x\"}"`, `,"headers":"{\"A\":\"******\"}"`,
			`,"headers":"{\"X Bad\":\"1\"}"`, `,"headers":"{\"A\":\"1\",\"a\":\"2\"}"`, // 送不出去、大小寫重複
			`,"schedule":"0 0 30 2 *"`, `,"schedule":"0 0 * * 7"`, `,"name":"  "`, // 永遠不會執行、星期日要寫 0、只有空白
		} {
			amy.do("POST", "/tasks/", body("x", target.URL, extra), 400)
		}
		eq(t, "驗證失敗後的任務數", amy.do("GET", "/tasks/", "", 200)["total"], 0)

		// created_by 一律看 session，請求裡帶的不算
		task := amy.do("POST", "/tasks/", body("alpha", target.URL, `,"created_by":"evil","headers":"{\"X-Token\":\"secret-token\"}"`), 200)
		id, _ = task["id"].(string)
		eq(t, "status", task["status"], "disabled")
		eq(t, "created_by", task["created_by"], "amy")
		eq(t, "timeout_seconds", task["timeout_seconds"], 10)
		eq(t, "headers", task["headers"], `{"X-Token":"******"}`)
		got := amy.do("GET", "/tasks/"+id, "", 200)
		eq(t, "讀回的 headers", got["headers"], `{"X-Token":"******"}`)
		eq(t, "recent_results", got["recent_results"], "[]")
		amy.do("GET", "/tasks/none", "", 404)
	})

	sub("修改：遮罩的 header 沿用舊值，換目標就不行", func(t *testing.T) {
		masked := `,"headers":"{\"X-Token\":\"******\"}"`
		boss.do("PUT", "/tasks/"+id, body("alpha2", target.URL+"/other", masked), 200)
		var task models.Task
		if err := db.First(&task, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		eq(t, "DB 的 headers", task.Headers, `{"X-Token":"secret-token"}`)
		eq(t, "name", task.Name, "alpha2")
		eq(t, "省略 status 沿用現值", task.Status, "disabled")
		eq(t, "created_by/updated_by", task.CreatedBy+"/"+task.UpdatedBy, "amy/boss")
		amy.do("PUT", "/tasks/"+id, body("alpha2", "http://127.0.0.1:1/", masked), 400)
		amy.do("PUT", "/tasks/"+id, body("alpha2", target.URL, `,"headers":"{\"X Bad\":\"1\"}"`), 400)
		amy.do("PUT", "/tasks/none", body("x", target.URL, ""), 404)
	})

	sub("修改：期間被別人改過就不存", func(t *testing.T) {
		at := int64(boss.do("GET", "/tasks/"+id, "", 200)["updated_at"].(float64))
		amy.do("PUT", "/tasks/"+id, body("stale", target.URL, fmt.Sprintf(`,"updated_at":%d`, at-1)), 409)
		eq(t, "被擋下後的名稱", amy.do("GET", "/tasks/"+id, "", 200)["name"], "alpha2")
		amy.do("PUT", "/tasks/none", body("x", target.URL, `,"updated_at":1`), 404)
		amy.do("PUT", "/tasks/"+id, body("alpha2", target.URL, fmt.Sprintf(`,"updated_at":%d,"headers":"{\"X-Token\":\"******\"}"`, at)), 200)
	})

	sub("貼上的前後空白會去掉", func(t *testing.T) {
		got := amy.do("POST", "/tasks/", body(" 空白 ", " "+target.URL+" ", `,"schedule":" CRON_TZ=UTC 0 0 1 1 * "`), 200)
		eq(t, "名稱 endpoint 排程", []any{got["name"], got["endpoint"], got["schedule"]}, fmt.Sprint([]any{"空白", target.URL, "CRON_TZ=UTC 0 0 1 1 *"}))
		eq(t, "allowed", amy.do("POST", "/allowed-targets/check", `{"type":"http","endpoint":" `+target.URL+` "}`, 200)["allowed"], true)
		amy.do("POST", "/tasks/cron/preview", `{"schedule":" CRON_TZ=UTC 0 0 1 1 * "}`, 200)
		amy.do("DELETE", fmt.Sprint("/tasks/", got["id"]), "", 200)
	})

	sub("搜尋的 % _ 是一般字元", func(t *testing.T) {
		p := amy.do("POST", "/tasks/", body("50%_off", target.URL, ""), 200)["id"]
		boss.do("POST", "/tasks/group", `{"name":"plain"}`, 200)
		for path, want := range map[string]int{
			"/tasks/?name=%25": 1, "/tasks/?name=_": 1, "/tasks/?name=0%25_o": 1, "/tasks/?name=%5C": 0, "/tasks/group/?name=_": 0, "/users/?name=%25": 0,
		} {
			eq(t, path, boss.do("GET", path, "", 200)["total"], want)
		}
		amy.do("DELETE", fmt.Sprint("/tasks/", p), "", 200)
	})

	sub("切換狀態與列表篩選", func(t *testing.T) {
		amy.do("PATCH", "/tasks/"+id+"/status", `{"status":"paused"}`, 400)
		amy.do("PATCH", "/tasks/none/status", `{"status":"enabled"}`, 404)
		amy.do("PATCH", "/tasks/"+id+"/status", `{"status":"enabled"}`, 200)
		if got := amy.do("GET", "/tasks/"+id, "", 200); got["next_run_at"] == nil {
			t.Error("啟用後沒有下次執行時間")
		}
		amy.do("PATCH", "/tasks/"+id+"/status", `{"status":"disabled"}`, 200)
		if got := amy.do("GET", "/tasks/"+id, "", 200); got["next_run_at"] != nil {
			t.Error("停用後還有下次執行時間")
		}
		amy.do("POST", "/tasks/", body("beta", target.URL, ""), 200)
		for q, want := range map[string]int{"": 2, "name=ALPHA": 1, "status=enabled": 0, "type=rpc": 0, "group_id=none": 2} {
			eq(t, "total "+q, amy.do("GET", "/tasks/?"+q, "", 200)["total"], want)
		}
		page := amy.do("GET", "/tasks/?sort_field=name&sort_order=asc&limit=1&offset=1", "", 200)["tasks"].([]any)
		eq(t, "第二頁", len(page), 1)
		eq(t, "第二頁的任務", page[0].(map[string]any)["name"], "beta")
	})

	sub("立即執行", func(t *testing.T) {
		amy.do("POST", "/tasks/none/run", "", 404)
		amy.do("POST", "/tasks/"+id+"/run", `{"repeat":1001}`, 400)
		amy.do("POST", "/tasks/"+id+"/run", `{"interval_ms":1}`, 400)
		amy.do("DELETE", "/tasks/"+id+"/run", "", 404)

		run := amy.do("POST", "/tasks/"+id+"/run", `{"repeat":3,"interval_ms":100}`, 200)
		b := waitBatch(t, id, run["batch_id"].(string))
		eq(t, "completed failed", []any{b["completed"], b["failed"]}, "[3 0]")
		logs := b["logs"].([]any)
		eq(t, "logs", len(logs), 3)
		eq(t, "status", logs[0].(map[string]any)["status"], "success")
		eq(t, "目標收到的 token", token.Load(), "secret-token") // 修改時帶遮罩，送出去的仍是原值

		unknown := amy.do("GET", "/tasks/"+id+"/run/none", "", 200)
		eq(t, "不存在的批次", []any{unknown["running"], unknown["completed"], unknown["logs"]}, "[false 0 []]")

		// 卡住的批次：同任務不能再開，全站看得到，取消後留下一筆失敗紀錄
		slow, _ := amy.do("POST", "/tasks/", body("slow", target.URL+"/slow", `,"retry_count":2`), 200)["id"].(string)
		batch, _ := amy.do("POST", "/tasks/"+slow+"/run", "", 200)["batch_id"].(string) // body 可省略
		amy.do("POST", "/tasks/"+slow+"/run", "", 409)
		active := boss.do("GET", "/tasks/runs/active", "", 200)["list"].([]any)
		eq(t, "進行中批次", len(active), 1)
		eq(t, "進行中批次的任務", active[0].(map[string]any)["task_name"], "slow")
		amy.do("DELETE", "/tasks/"+slow+"/run", "", 200)
		b = waitBatch(t, slow, batch)
		logs = b["logs"].([]any)
		eq(t, "取消後的紀錄數（不再重試）", len(logs), 1)
		last := logs[0].(map[string]any)
		eq(t, "取消後的紀錄", []any{last["status"], last["is_final_attempt"]}, "[failed true]")
		eq(t, "進行中批次", len(boss.do("GET", "/tasks/runs/active", "", 200)["list"].([]any)), 0)
	})

	sub("執行紀錄與重試", func(t *testing.T) {
		fail, _ := amy.do("POST", "/tasks/", body("fail", target.URL+"/fail", `,"retry_count":2`), 200)["id"].(string)
		fb := waitBatch(t, fail, amy.do("POST", "/tasks/"+fail+"/run", "", 200)["batch_id"].(string))
		eq(t, "completed failed（重試不重複算）", []any{fb["completed"], fb["failed"]}, "[1 1]")
		for q, want := range map[string]int{
			"task_id=" + fail: 3, "task_id=" + fail + "&final_only=true": 1, "task_id=" + fail + "&source=cron": 0,
			"task_id=" + fail + "&status=success": 0, "task_name=FAI": 3, "task_name=%25": 0, "task_id=" + id: 3,
		} {
			eq(t, "total "+q, amy.do("GET", "/tasks/logs/?"+q, "", 200)["total"], want)
		}
		final := amy.do("GET", "/tasks/logs/?final_only=true&task_id="+fail, "", 200)["logs"].([]any)[0].(map[string]any)
		attempts := amy.do("GET", fmt.Sprint("/tasks/logs/?run_id=", final["run_id"]), "", 200)["logs"].([]any)
		for i, a := range attempts {
			eq(t, "嘗試順序", a.(map[string]any)["attempt_number"], i+1)
		}
		eq(t, "單筆紀錄", amy.do("GET", fmt.Sprint("/tasks/logs/", final["id"]), "", 200)["attempt_number"], 3)
		amy.do("GET", "/tasks/logs/none", "", 404)
		eq(t, "手動失敗不計入連續失敗", amy.do("GET", "/tasks/"+fail, "", 200)["consecutive_failures"], 0)
	})

	sub("統計只算排程的最終結果", func(t *testing.T) {
		now := time.Now().Unix()
		ms := int64(50)
		for i, status := range []string{"success", "success", "success", "failed"} {
			if err := db.Create(&models.TaskExecutionLog{ID: fmt.Sprint("c", i), TaskID: id, Status: status, StartedAt: now + int64(i), DurationMs: &ms, Output: "{}", Source: "cron", AttemptNumber: 1, IsFinalAttempt: true}).Error; err != nil {
				t.Fatal(err)
			}
		}
		// 重試中間的失敗不算
		if err := db.Create(&models.TaskExecutionLog{ID: "mid", TaskID: id, Status: "failed", StartedAt: now, Output: "{}", Source: "cron", AttemptNumber: 1}).Error; err != nil {
			t.Fatal(err)
		}
		st := amy.do("GET", "/tasks/"+id+"/stats", "", 200)
		eq(t, "成功率 平均耗時 近期失敗", []any{st["success_rate_30d"], st["avg_duration_ms_30d"], st["recent_fail_count"]}, "[75 50 1]")
		eq(t, "recent_results", amy.do("GET", "/tasks/"+id, "", 200)["recent_results"], "[success success success failed]")
		d := amy.do("GET", "/dashboard/stats", "", 200)
		eq(t, "24h 次數 成功率 停用數", []any{d["executions_24h"], d["success_rate_24h"], d["total_tasks_disabled"]}, "[4 75 4]")
		eq(t, "失敗排行", len(d["top_failing_tasks_24h"].([]any)), 1)

		// 停用的任務不會再跑，不該一直列在「連續失敗中」
		db.Exec("UPDATE tasks SET consecutive_failures = 2 WHERE id = ?", id)
		failing := func() int { return len(amy.do("GET", "/dashboard/stats", "", 200)["currently_failing"].([]any)) }
		eq(t, "停用時的連續失敗中", failing(), 0)
		amy.do("PATCH", "/tasks/"+id+"/status", `{"status":"enabled"}`, 200)
		eq(t, "啟用時的連續失敗中", failing(), 1)
		amy.do("PATCH", "/tasks/"+id+"/status", `{"status":"disabled"}`, 200)
	})

	sub("gRPC 任務", func(t *testing.T) {
		lis, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		var meta atomic.Value
		srv := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			md, _ := metadata.FromIncomingContext(ctx)
			meta.Store(strings.Join(md.Get("x-token"), ","))
			return next(ctx, req)
		}))
		healthpb.RegisterHealthServer(srv, health.NewServer())
		reflection.Register(srv)
		go func() { _ = srv.Serve(lis) }()
		defer srv.Stop()

		// run 建任務、執行一次，回傳最後一筆紀錄與紀錄數
		run := func(name, method, payload string) (map[string]any, int) {
			t.Helper()
			rpc := amy.do("POST", "/tasks/", body(name, lis.Addr().String(), fmt.Sprintf(`,"type":"rpc","method":%q,"payload":%q,"retry_count":1,"headers":"{\"X-Token\":\"rpc-secret-token\"}"`, method, payload)), 200)["id"].(string)
			logs := waitBatch(t, rpc, amy.do("POST", "/tasks/"+rpc+"/run", "", 200)["batch_id"].(string))["logs"].([]any)
			return logs[len(logs)-1].(map[string]any), len(logs)
		}
		got, _ := run("rpc-ok", "grpc.health.v1.Health/Check", `{"service":""}`)
		eq(t, "成功的呼叫", []any{got["status"], got["error_message"]}, "[success ]")
		if out := fmt.Sprint(got["output"]); !strings.Contains(out, "SERVING") {
			t.Errorf("output = %s", out)
		}
		eq(t, "metadata", meta.Load(), "rpc-secret-token")

		// 方法不存在、payload 錯誤重試也沒用；伺服器回錯誤才重試
		for _, c := range []struct {
			name, method, payload string
			attempts              int
		}{
			{"rpc-no-method", "grpc.health.v1.Health/Nope", "", 1},
			{"rpc-bad-payload", "grpc.health.v1.Health/Check", `{"nope":1}`, 1},
			{"rpc-server-error", "grpc.health.v1.Health/Check", `{"service":"unknown"}`, 2},
		} {
			got, n := run(c.name, c.method, c.payload)
			eq(t, c.name, []any{got["status"], n}, fmt.Sprint([]any{"failed", c.attempts}))
		}
	})

	sub("群組", func(t *testing.T) {
		sign := `"sign":{"secret":"s3cret-value","template":"{{body}}"}`
		amy.do("POST", "/tasks/group", `{"name":"g",`+sign+`}`, 403)
		amy.do("POST", "/tasks/group", `{"name":""}`, 400)
		g := boss.do("POST", "/tasks/group", `{"name":"g","description":"d","status":"enabled"}`, 200)
		gid, _ := g["id"].(string)
		amy.do("PUT", "/tasks/group/"+gid, `{"name":"g",`+sign+`}`, 403)
		amy.do("POST", "/tasks/group", `{"name":" g "}`, 400) // 同名
		other := amy.do("POST", "/tasks/group", `{"name":"g2"}`, 200)
		opath := fmt.Sprint("/tasks/group/", other["id"])
		amy.do("PUT", opath, `{"name":"g"}`, 400)
		amy.do("PUT", opath, fmt.Sprintf(`{"name":"g3","updated_at":%d}`, int64(other["updated_at"].(float64))-1), 409)
		db.Exec("UPDATE task_groups SET name = 'g' WHERE id = ?", other["id"]) // 以前留下的同名群組仍能改描述
		amy.do("PUT", opath, `{"name":"g","description":"x"}`, 200)
		amy.do("DELETE", opath, "", 200)
		amy.do("GET", "/tasks/group/none", "", 404)
		amy.do("PATCH", "/tasks/group/none/status", `{"status":"enabled"}`, 404)
		amy.do("PATCH", "/tasks/group/"+gid+"/status", `{"status":""}`, 400)

		in := func(name, status string) string {
			s, _ := amy.do("POST", "/tasks/", body(name, target.URL, fmt.Sprintf(`,"group_id":%q,"status":%q`, gid, status)), 200)["id"].(string)
			return s
		}
		a, b := in("ga", "enabled"), in("gb", "disabled")
		groups := amy.do("GET", "/tasks/group/?name=G", "", 200)["groups"].([]any)
		eq(t, "task_count", groups[0].(map[string]any)["task_count"], 2)

		// 停用群組連動停用任務；重新啟用不會恢復
		got := amy.do("PATCH", "/tasks/group/"+gid+"/status", `{"status":"disabled"}`, 200)
		eq(t, "名稱 描述 狀態", []any{got["name"], got["description"], got["status"]}, "[g d disabled]")
		ta := amy.do("GET", "/tasks/"+a, "", 200)
		eq(t, "任務狀態", ta["status"], "disabled")
		eq(t, "下次執行", ta["next_run_at"], nil)
		amy.do("PATCH", "/tasks/group/"+gid+"/status", `{"status":"enabled"}`, 200)
		eq(t, "重新啟用群組後的任務", amy.do("GET", "/tasks/"+a, "", 200)["status"], "disabled")

		// 刪除群組：啟用中的任務停用並列在回應，任務本身保留
		amy.do("PATCH", "/tasks/"+a+"/status", `{"status":"enabled"}`, 200)
		gone := amy.do("DELETE", "/tasks/group/"+gid, "", 200)["deactivated_tasks"].([]any)
		eq(t, "停用的任務數", len(gone), 1)
		eq(t, "停用的任務", gone[0].(map[string]any)["id"], a)
		for _, x := range []string{a, b} {
			got := amy.do("GET", "/tasks/"+x, "", 200)
			eq(t, "group_id status", []any{got["group_id"], got["status"]}, "[<nil> disabled]")
		}
		amy.do("DELETE", "/tasks/group/"+gid, "", 404)
	})

	sub("群組簽名的密鑰不外流", func(t *testing.T) {
		g := boss.do("POST", "/tasks/group", `{"name":"s","sign":{"secret":"s3cret-value","template":"{{body}}","algorithm":"sha256","encoding":"hex","headers":"{\"X-Sign\":\"{{signature}}\"}"}}`, 200)
		got := amy.do("GET", fmt.Sprint("/tasks/group/", g["id"]), "", 200)["sign"].(map[string]any)
		eq(t, "secret", got["secret"], "******")
		var raw string
		db.Raw("SELECT sign_secret FROM task_groups WHERE id = ?", g["id"]).Scan(&raw)
		if raw == "" || strings.Contains(raw, "s3cret") {
			t.Errorf("DB 裡的密鑰沒有加密：%q", raw)
		}
	})

	sub("排程預覽", func(t *testing.T) {
		next := amy.do("POST", "/tasks/cron/preview", `{"schedule":"*/5 * * * *"}`, 200)["next"].([]any)
		eq(t, "筆數", len(next), 5)
		eq(t, "間隔", next[1].(float64)-next[0].(float64), 300)
		amy.do("POST", "/tasks/cron/preview", `{"schedule":"bad"}`, 400)
		amy.do("POST", "/tasks/cron/preview", `{}`, 400)
	})

	sub("移除允許目標後擋下任務，刪除任務連同紀錄", func(t *testing.T) {
		list := amy.do("GET", "/allowed-targets/", "", 200)
		tg := list["targets"].([]any)[0].(map[string]any)
		eq(t, "涵蓋的任務數", tg["task_count"], amy.do("GET", "/tasks/", "", 200)["total"])
		boss.do("DELETE", fmt.Sprint("/allowed-targets/", tg["id"]), "", 200)
		eq(t, "target_allowed", amy.do("GET", "/tasks/"+id, "", 200)["target_allowed"], false)
		amy.do("PATCH", "/tasks/"+id+"/status", `{"status":"enabled"}`, 400) // 啟用了也只會失敗
		amy.do("PATCH", "/tasks/"+id+"/status", `{"status":"disabled"}`, 200)
		b := waitBatch(t, id, amy.do("POST", "/tasks/"+id+"/run", "", 200)["batch_id"].(string))
		eq(t, "執行結果", b["logs"].([]any)[0].(map[string]any)["status"], "failed")

		amy.do("DELETE", "/tasks/"+id, "", 200)
		amy.do("DELETE", "/tasks/"+id, "", 404)
		eq(t, "刪除後的紀錄", amy.do("GET", "/tasks/logs/?task_id="+id, "", 200)["total"], 0)
	})
}
