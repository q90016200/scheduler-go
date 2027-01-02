package router

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/scheduler"
)

const (
	pkRPID   = "localhost"
	pkOrigin = "http://localhost:8080"

	flagUP = 0x01 // 有人碰了裝置
	flagUV = 0x04 // 裝置有解鎖（指紋、PIN）
	flagAT = 0x40 // 附上新憑證的公鑰
)

var b64 = base64.RawURLEncoding

// device 模擬驗證裝置（手機、筆電的 passkey）：一把 P-256 金鑰。
// 測試直接改欄位，做出來源不對、沒解鎖、計數器倒退等回應
type device struct {
	key    *ecdsa.PrivateKey
	id     []byte
	user   string // user handle，註冊時由伺服器給（base64url）
	count  uint32
	flags  byte
	origin string
	rpID   string
}

func newDevice(t *testing.T) *device {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &device{key: key, id: id, flags: flagUP | flagUV, origin: pkOrigin, rpID: pkRPID}
}

func (d *device) clientData(typ string, opts map[string]any) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": opts["challenge"], "origin": d.origin, "crossOrigin": false})
	return b
}

// authData 每次使用計數器 +1
func (d *device) authData(flags byte) []byte {
	d.count++
	h := sha256.Sum256([]byte(d.rpID))
	return binary.BigEndian.AppendUint32(append(h[:], flags), d.count)
}

func (d *device) response(resp map[string]string) string {
	id := b64.EncodeToString(d.id)
	b, _ := json.Marshal(map[string]any{"id": id, "rawId": id, "type": "public-key", "response": resp})
	return string(b)
}

// create 相當於 navigator.credentials.create；begin 是 register/begin 的回應
func (d *device) create(t *testing.T, begin map[string]any) string {
	t.Helper()
	opts := begin["publicKey"].(map[string]any)
	d.user = opts["user"].(map[string]any)["id"].(string)
	pub, err := d.key.PublicKey.Bytes() // 0x04 || X(32) || Y(32)
	if err != nil {
		t.Fatal(err)
	}
	// 以下手寫固定長度的 CBOR，省一個相依套件
	auth := bytes.Join([][]byte{
		d.authData(d.flags | flagAT), make([]byte, 16), {0, byte(len(d.id))}, d.id,
		{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 32}, pub[1:33], // kty=EC2, alg=ES256, crv=P-256, x
		{0x22, 0x58, 32}, pub[33:], // y
	}, nil)
	att := bytes.Join([][]byte{
		[]byte("\xa3\x63fmt\x64none\x67attStmt\xa0\x68authData\x58"), {byte(len(auth))}, auth,
	}, nil)
	return d.response(map[string]string{
		"clientDataJSON":    b64.EncodeToString(d.clientData("webauthn.create", opts)),
		"attestationObject": b64.EncodeToString(att),
	})
}

// get 相當於 navigator.credentials.get；begin 是 login/begin 的回應
func (d *device) get(t *testing.T, begin map[string]any) string {
	t.Helper()
	cd := d.clientData("webauthn.get", begin["publicKey"].(map[string]any))
	auth := d.authData(d.flags)
	cdHash := sha256.Sum256(cd)
	sum := sha256.Sum256(append(bytes.Clone(auth), cdHash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, d.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return d.response(map[string]string{
		"clientDataJSON":    b64.EncodeToString(cd),
		"authenticatorData": b64.EncodeToString(auth),
		"signature":         b64.EncodeToString(sig),
		"userHandle":        d.user,
	})
}

// passkey 註冊、登入、刪除走真的路由與 PostgreSQL，裝置用 device 模擬。步驟有先後，所以是一條龍
func TestPasskeyFlow(t *testing.T) {
	db := flowDB(t)

	// 沒設定網域 = 關閉
	off := &client{t: t, h: SetupRouter(gin.New(), app.NewAppServices(db, scheduler.NewCronScheduler(db)), db)}
	if off.do("GET", "/auth/passkey/enabled", "", 200)["enabled"] != false {
		t.Error("沒設定時應該是關閉")
	}
	off.do("POST", "/auth/passkey/login/begin", "", 404)

	config.AppConfig.WebAuthnRPID, config.AppConfig.WebAuthnOrigins = pkRPID, []string{pkOrigin} // flowDB 會還原
	svc := app.NewAppServices(db, scheduler.NewCronScheduler(db))
	h := SetupRouter(gin.New(), svc, db)
	// enroll 建帳號並綁好 2FA，回傳使用者 id、完整登入的瀏覽器與備用碼
	enroll := func(name string, admin bool) (string, *client, []any) {
		t.Helper()
		u, err := svc.UserService.CreateUser(models.CreateUserReq{UserName: name, Password: testPW, IsAdmin: admin})
		if err != nil {
			t.Fatal(err)
		}
		tok, err := svc.AuthService.CreateSession(u, models.MFA_NEED_ENROLL, "", "")
		if err != nil {
			t.Fatal(err)
		}
		c := &client{t: t, h: h, cookie: tok}
		secret, _ := c.do("POST", "/auth/mfa/enroll/start", "{}", 200)["secret"].(string)
		codes, _ := c.do("POST", "/auth/mfa/enroll/confirm", `{"code":"`+code(secret, time.Now(), 0)+`"}`, 200)["recovery_codes"].([]any)
		return u.ID, c, codes
	}
	_, boss, _ := enroll("boss", true)
	amyID, amy, codes := enroll("amy", false)
	amyPath := "/users/" + amyID

	// begin 開始註冊：要密碼 + 驗證碼（每次用掉一組備用碼）
	begin := func() map[string]any {
		t.Helper()
		c := codes[0].(string)
		codes = codes[1:]
		return amy.do("POST", "/auth/passkeys/register/begin", fmt.Sprintf(`{"password":%q,"code":%q}`, testPW, c), 200)
	}
	const finish = "/auth/passkeys/register/finish"
	// login 用全新的瀏覽器走一次 passkey 登入
	login := func(d *device, want int) *client {
		t.Helper()
		c := &client{t: t, h: h}
		resp := c.do("POST", "/auth/passkey/login/finish", d.get(t, c.do("POST", "/auth/passkey/login/begin", "", 200)), want)
		if want == 200 {
			if resp["mfa_state"] != models.MFA_OK {
				t.Errorf("mfa_state = %v", resp["mfa_state"])
			}
			c.do("GET", "/tasks/", "", 200) // 不用再輸入密碼或驗證碼
		} else if c.cookie != "" {
			t.Error("登入失敗卻拿到 session")
		}
		return c
	}
	// with 暫時改掉裝置的一個屬性
	with := func(d *device, f func(*device)) *device {
		bad := *d
		f(&bad)
		return &bad
	}
	noUV := func(d *device) { d.flags = flagUP }
	badOrigin := func(d *device) { d.origin = "http://evil.test" }
	badRP := func(d *device) { d.rpID = "evil.test" }

	if amy.do("GET", "/auth/passkey/enabled", "", 200)["enabled"] != true {
		t.Error("有設定時應該是啟用")
	}

	// 註冊：沒登入、密碼錯、驗證碼錯都不行
	(&client{t: t, h: h}).do("POST", "/auth/passkeys/register/begin", "{}", 401)
	amy.do("POST", "/auth/passkeys/register/begin", fmt.Sprintf(`{"password":"wrong-password","code":%q}`, codes[0]), 400)
	amy.do("POST", "/auth/passkeys/register/begin", `{"password":"`+testPW+`","code":"zzzzz-zzzzz"}`, 400)

	d := newDevice(t)
	for _, bad := range []func(*device){noUV, badOrigin, badRP} {
		amy.do("POST", finish, with(d, bad).create(t, begin()), 400)
	}
	amy.do("POST", finish, "{}", 400)
	amy.do("POST", finish, strings.Repeat("x", 64<<10+1), 400)
	opts := begin()
	boss.do("POST", finish, d.create(t, opts), 400) // 別人開始的註冊不能由我完成
	amy.do("POST", finish, d.create(t, opts), 400)  // 而且那個挑戰已經作廢

	resp := d.create(t, begin())
	row := amy.do("POST", finish+"?name=phone", resp, 200)
	pkID := b64.EncodeToString(d.id)
	if row["id"] != pkID || row["name"] != "phone" || row["credential"] != nil {
		t.Errorf("新增的 passkey %v", row)
	}
	amy.do("POST", finish, resp, 400) // 重送
	// 再註冊時要告訴瀏覽器這個裝置已經有了
	if ex, _ := begin()["publicKey"].(map[string]any)["excludeCredentials"].([]any); len(ex) != 1 || ex[0].(map[string]any)["id"] != pkID {
		t.Errorf("excludeCredentials = %v", ex)
	}

	// 登入
	login(d, 200)
	list := amy.do("GET", "/auth/passkeys", "", 200)["list"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["last_used_at"] == float64(0) {
		t.Errorf("passkey 清單 %v", list)
	}
	for _, bad := range []func(*device){
		noUV, badOrigin, badRP,
		func(d *device) { d.key = newDevice(t).key }, // 簽章不對
		func(d *device) { d.id = newDevice(t).id },   // 沒註冊過的憑證
		func(d *device) { d.user = b64.EncodeToString([]byte("nobody")) },
		func(d *device) { d.count = 0 }, // 計數器倒退：金鑰可能被複製
	} {
		login(with(d, bad), 400)
	}
	// 同一份回應只能用一次；註冊的挑戰不能拿來登入
	c := &client{t: t, h: h}
	resp = d.get(t, c.do("POST", "/auth/passkey/login/begin", "", 200))
	c.do("POST", "/auth/passkey/login/finish", resp, 200)
	(&client{t: t, h: h}).do("POST", "/auth/passkey/login/finish", resp, 400)
	(&client{t: t, h: h}).do("POST", "/auth/passkey/login/finish", d.get(t, begin()), 400)
	login(d, 200) // 前面的失敗不影響正常登入

	// 帳號停用就不能登入，啟用後恢復
	boss.do("PATCH", amyPath+"/status", `{"status":"disabled"}`, 200)
	login(d, 400)
	boss.do("PATCH", amyPath+"/status", `{"status":"enabled"}`, 200)
	amy = login(d, 200)

	// 刪除：只能刪自己的，刪掉後不能再登入
	boss.do("DELETE", "/auth/passkeys/"+pkID, "", 404)
	amy.do("DELETE", "/auth/passkeys/"+pkID, "", 200)
	amy.do("DELETE", "/auth/passkeys/"+pkID, "", 404)
	login(d, 400)

	// 管理員重設 2FA 會連 passkey 一起清掉
	d2 := newDevice(t)
	if row := amy.do("POST", finish, d2.create(t, begin()), 200); row["name"] != "passkey" {
		t.Errorf("沒取名的預設名稱 = %v", row["name"])
	}
	amy = login(d2, 200)
	boss.do("POST", amyPath+"/reset-mfa", "", 200)
	amy.do("GET", "/auth/me", "", 401)
	login(d2, 400)
}
