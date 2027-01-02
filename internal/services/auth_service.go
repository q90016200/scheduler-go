package services

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/notify"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrUserDisabled = errors.New("帳號已停用")

// ErrInvalidCredentials 使用者不存在或密碼不符；兩者刻意不區分，避免洩漏帳號是否存在。
// 其他錯誤（DB 連線等）原樣回傳，讓 controller 記 log 回 500，不被當成「密碼錯誤」吞掉
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrSessionRevoked 驗證通過到發 session 之間，密碼被改或舊 session 被撤銷
var ErrSessionRevoked = errors.New("session revoked")

// ErrLoginLocked 同一個「帳號 + IP」連續輸錯太多次
var ErrLoginLocked = errors.New("login locked")

const (
	maxLoginFailures = 5
	loginLockFor     = 15 * time.Minute
)

type AuthService struct {
	db      *gorm.DB
	limiter *loginLimiter
}

func NewAuthService(db *gorm.DB) *AuthService {
	return &AuthService{db: db, limiter: newLoginLimiter()}
}

// Authenticate 驗證帳密。鎖定以「帳號 + IP」為單位：別人亂試只會鎖住他自己的 IP，鎖不到真正的使用者。
// 密碼對了不會清掉失敗次數：要等兩步驟驗證也過了（LoginCompleted）才清，
// 不然知道密碼的人可以「登入 → 猜 4 次驗證碼 → 重新登入」無限循環
func (s *AuthService) Authenticate(username, password, ip string) (*models.User, error) {
	release, ok := s.BeginAttempt(username, ip)
	if !ok {
		return nil, ErrLoginLocked
	}
	defer release()
	user, err := s.checkPassword(username, password)
	if errors.Is(err, ErrInvalidCredentials) {
		s.fail(username, ip)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if user.Status == models.STATUS_DISABLED {
		return nil, ErrUserDisabled
	}
	return user, nil
}

// MFAFailed 兩步驟驗證碼錯誤，跟密碼錯誤算在同一個「帳號 + IP」額度裡；回傳是否已被鎖
func (s *AuthService) MFAFailed(username, ip string) bool {
	return s.fail(username, ip)
}

// fail 記一次失敗；剛好這次被鎖時發安全通知（之後鎖定期間不會重複發）。回傳是否被鎖
func (s *AuthService) fail(username, ip string) bool {
	if !s.limiter.fail(limiterKey(username, ip)) {
		return false
	}
	notify.Security(fmt.Sprintf("帳號 %s 連續輸錯 %d 次，已鎖定 %d 分鐘\nIP：%s", username, maxLoginFailures, int(loginLockFor.Minutes()), ip))
	return true
}

// BeginAttempt 驗證密碼或驗證碼「之前」先占一個名額，驗證完（失敗要先記 fail）再 release。
// 只在事前看有沒有被鎖的話，同時送出的一大批請求會在第一次失敗記下來之前全部通過
func (s *AuthService) BeginAttempt(username, ip string) (release func(), ok bool) {
	return s.limiter.begin(limiterKey(username, ip))
}

// LoginCompleted 密碼與兩步驟驗證都通過，清掉失敗次數
func (s *AuthService) LoginCompleted(username, ip string) {
	s.limiter.reset(limiterKey(username, ip))
}

func limiterKey(username, ip string) string {
	return username + "|" + ip
}

// VerifyPassword 敏感操作前再確認一次密碼；錯了跟登入失敗算同一個額度
func (s *AuthService) VerifyPassword(username, password, ip string) error {
	release, ok := s.BeginAttempt(username, ip)
	if !ok {
		return ErrLoginLocked
	}
	defer release()
	_, err := s.checkPassword(username, password)
	if errors.Is(err, ErrInvalidCredentials) {
		s.fail(username, ip)
	}
	return err
}

// dummyHash 帳號不存在時也照樣算一次 bcrypt，否則回應時間（1ms 與 60ms）就洩漏了帳號存不存在
var dummyHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("dummy"), bcrypt.DefaultCost)
	return h
})

func (s *AuthService) checkPassword(username, password string) (*models.User, error) {
	var user models.User
	if err := s.db.Where("user_name = ?", username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	return &user, nil
}

// CreateSession 建立新 session，回傳要放進 cookie 的原始 token（DB 只存 hash）。
// mfaState 決定這個 session 能做什麼（見 models.MFA_*）
// user 是剛驗證過的那份資料：驗證到這裡之間密碼被改掉就不發（ErrSessionRevoked）
func (s *AuthService) CreateSession(user *models.User, mfaState, ip, userAgent string) (string, error) {
	return s.issueSession(user, nil, mfaState, ip, userAgent)
}

// CreatePasskeySession passkey 登入用：驗證後那把 passkey 剛被刪掉（重設 2FA）就不發
func (s *AuthService) CreatePasskeySession(user *models.User, passkeyID, ip, userAgent string) (string, error) {
	return s.issueSession(user, func(tx *gorm.DB) *gorm.DB {
		return tx.Select("id").Limit(1).Find(&models.Passkey{}, "id = ? AND user_id = ?", passkeyID, user.ID)
	}, models.MFA_OK, ip, userAgent)
}

// RotateSession 刪掉舊 session、換一個新的。舊的已經不在（驗證途中被撤銷：重設 2FA、改密碼、換手機、登出）就不發
func (s *AuthService) RotateSession(old *models.Session, mfaState, ip, userAgent string) (string, error) {
	return s.issueSession(&old.User, func(tx *gorm.DB) *gorm.DB {
		return tx.Where("id = ?", old.ID).Delete(&models.Session{})
	}, mfaState, ip, userAgent)
}

// issueSession 先鎖住使用者那一列再發。撤銷 session 的交易也都先鎖同一列，所以只有兩種順序：
// 撤銷先完成 → 這裡看得到（密碼變了，或 proof 的舊 session／passkey 不在）；這裡先完成 → 撤銷會刪到新的 session。
// proof 是額外的登入憑據，沒有命中任何一列就不發；nil 代表只靠密碼
func (s *AuthService) issueSession(user *models.User, proof func(tx *gorm.DB) *gorm.DB, mfaState, ip, userAgent string) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	if len(userAgent) > 255 {
		userAgent = userAgent[:255]
	}
	userAgent = strings.ToValidUTF8(userAgent, "") // 切在字中間或本來就是亂碼，Postgres 會拒收、登入變 500
	sess := models.Session{
		ID:        hashToken(token),
		UserID:    user.ID,
		MFAState:  mfaState,
		ExpiresAt: time.Now().Add(time.Duration(config.AppConfig.SessionMaxAgeSeconds) * time.Second).Unix(),
		IP:        ip,
		UserAgent: userAgent,
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var locked models.User
		err := lockUser(tx).Select("id").First(&locked, "id = ? AND password = ?", user.ID, user.Password).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSessionRevoked
		}
		if err != nil {
			return err
		}
		if proof != nil {
			res := proof(tx)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return ErrSessionRevoked
			}
		}
		return tx.Create(&sess).Error
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// LoadSession 用 cookie token 找出 session（連同使用者，一個查詢）；過期、找不到、帳號停用都回 gorm.ErrRecordNotFound
func (s *AuthService) LoadSession(token string) (*models.Session, error) {
	var sess models.Session
	err := s.db.Joins("User").
		Where(`sessions.id = ? AND sessions.expires_at > ? AND "User".status = ?`,
			hashToken(token), time.Now().Unix(), models.STATUS_ENABLED).
		First(&sess).Error
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *AuthService) DeleteSession(token string) error {
	return s.DeleteSessionByID(hashToken(token))
}

// DeleteSessionByID id 是 session 表的主鍵（token 的 hash）
func (s *AuthService) DeleteSessionByID(id string) error {
	return s.db.Where("id = ?", id).Delete(&models.Session{}).Error
}

// ChangeOwnPassword 自己改密碼：要先驗證舊密碼（錯誤次數跟登入共用額度）；成功後清掉這個人所有 session（呼叫端再發一個新的）
func (s *AuthService) ChangeOwnPassword(user *models.User, oldPassword, newPassword, ip string) error {
	if err := s.VerifyPassword(user.UserName, oldPassword, ip); err != nil {
		return err
	}
	hashed, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.User{}).Where("id = ?", user.ID).Update("password", hashed).Error; err != nil {
			return err
		}
		return deleteUserSessions(tx, user.ID)
	})
	if err == nil {
		user.Password = hashed // 呼叫端接著用這份資料發新 session
	}
	return err
}

// newToken 32 bytes 隨機值（base64url），用在 session cookie 與邀請連結；DB 只存 hashToken 後的值
func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func hashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

// lockUser 鎖住使用者那一列到交易結束；發 session 與撤銷 session 靠它排隊
func lockUser(tx *gorm.DB) *gorm.DB {
	return tx.Clauses(clause.Locking{Strength: "UPDATE"})
}

func deleteUserSessions(tx *gorm.DB, userID string) error {
	return tx.Where("user_id = ?", userID).Delete(&models.Session{}).Error
}

// loginLimiter 記錄登入失敗次數。
// ponytail: 存在記憶體，重啟就清空；本服務本來就只能跑一台（cron 不能多台重複跑），多台時要改存 DB
type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*loginEntry
	now     func() time.Time
}

type loginEntry struct {
	failures    int
	inFlight    int // 正在驗證、還不知道結果的次數
	lockedUntil time.Time
	lastFail    time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{entries: map[string]*loginEntry{}, now: time.Now}
}

func (l *loginLimiter) begin(key string) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	if e == nil {
		e = &loginEntry{}
		l.entries[key] = e
	}
	if l.now().Before(e.lockedUntil) || e.failures+e.inFlight >= maxLoginFailures {
		return nil, false
	}
	e.inFlight++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		e.inFlight--
		if *e == (loginEntry{}) && l.entries[key] == e { // 沒失敗過就不留
			delete(l.entries, key)
		}
	}, true
}

// fail 記一次失敗，回傳這次是否觸發鎖定
func (l *loginLimiter) fail(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.prune(now)
	e := l.entries[key]
	if e == nil {
		e = &loginEntry{}
		l.entries[key] = e
	}
	e.failures++
	e.lastFail = now
	if e.failures >= maxLoginFailures {
		e.lockedUntil = now.Add(loginLockFor)
		e.failures = 0
		return true
	}
	return false
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// prune 清掉超過鎖定時間沒有再失敗、也沒在鎖定中的紀錄，避免 map 無限長大
func (l *loginLimiter) prune(now time.Time) {
	for k, e := range l.entries {
		if e.inFlight == 0 && now.Sub(e.lastFail) > loginLockFor && now.After(e.lockedUntil) {
			delete(l.entries, k)
		}
	}
}
