package services

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/q90016200/scheduler-go/internal/models"
	"gorm.io/gorm"
)

var (
	// ErrPasskeyDisabled 沒設定 WEBAUTHN_RP_ID / WEBAUTHN_ORIGINS
	ErrPasskeyDisabled = errors.New("passkey 未啟用")
	// ErrPasskeyFailed 驗證失敗、挑戰過期、憑證不認得、帳號停用…（不區分，不給猜的人線索）
	ErrPasskeyFailed = errors.New("passkey 驗證失敗，請重試")
	// ErrPasskeyBusy 進行中的挑戰太多（擋大量只開始不完成的請求）
	ErrPasskeyBusy = errors.New("請稍後再試")
)

const (
	challengeTTL = 5 * time.Minute
	maxPending   = 1000
)

// PasskeyService WebAuthn 註冊與登入。登入用「可探索憑證」：不用先輸入帳號，瀏覽器直接列出這個網站的 passkey
type PasskeyService struct {
	db *gorm.DB
	wa *webauthn.WebAuthn // nil = 未啟用

	mu      sync.Mutex
	pending map[string]pendingChallenge // challenge → 開始時的資料；用一次就刪
}

// pendingChallenge 開始註冊/登入時發出的挑戰。
// ponytail: 存記憶體（本服務只能跑一台），重啟後進行到一半的人要重按一次
type pendingChallenge struct {
	data   webauthn.SessionData
	userID string // 註冊才有：只有發起的人能完成
}

func NewPasskeyService(db *gorm.DB, rpID string, origins []string) (*PasskeyService, error) {
	s := &PasskeyService{db: db, pending: map[string]pendingChallenge{}}
	if rpID == "" {
		return s, nil
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: "Schedule Go",
		RPOrigins:     origins,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired, // 可探索：登入不用先打帳號
			UserVerification: protocol.VerificationRequired,           // 要解鎖裝置（指紋、PIN），所以能當完整登入
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: challengeTTL},
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: challengeTTL},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("WebAuthn 設定錯誤: %w", err)
	}
	s.wa = wa
	return s, nil
}

func (s *PasskeyService) Enabled() bool { return s.wa != nil }

// passkeyUser 把 User 與他的 passkey 包成 webauthn.User
type passkeyUser struct {
	user  *models.User
	creds []webauthn.Credential
}

func (u *passkeyUser) WebAuthnID() []byte                         { return []byte(u.user.ID) }
func (u *passkeyUser) WebAuthnName() string                       { return u.user.UserName }
func (u *passkeyUser) WebAuthnDisplayName() string                { return u.user.UserName }
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (s *PasskeyService) loadUser(user *models.User) (*passkeyUser, error) {
	var rows []models.Passkey
	if err := s.db.Where("user_id = ?", user.ID).Find(&rows).Error; err != nil {
		return nil, err
	}
	pu := &passkeyUser{user: user}
	for _, r := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(r.Credential), &c); err != nil {
			return nil, err
		}
		pu.creds = append(pu.creds, c)
	}
	return pu, nil
}

func (s *PasskeyService) remember(d *webauthn.SessionData, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, p := range s.pending {
		if p.data.Expires.Before(now) {
			delete(s.pending, k)
		}
	}
	if len(s.pending) >= maxPending {
		return ErrPasskeyBusy
	}
	s.pending[d.Challenge] = pendingChallenge{data: *d, userID: userID}
	return nil
}

// take 取出並刪掉挑戰（一次性）；過期或不存在回 false
func (s *PasskeyService) take(challenge string) (pendingChallenge, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pending[challenge]
	delete(s.pending, challenge)
	return p, ok && p.data.Expires.After(time.Now())
}

// BeginRegister 回傳給瀏覽器 navigator.credentials.create 的參數
func (s *PasskeyService) BeginRegister(user *models.User) (*protocol.CredentialCreation, error) {
	if s.wa == nil {
		return nil, ErrPasskeyDisabled
	}
	pu, err := s.loadUser(user)
	if err != nil {
		return nil, err
	}
	exclude := make([]protocol.CredentialDescriptor, len(pu.creds))
	for i := range pu.creds {
		exclude[i] = pu.creds[i].Descriptor() // 同一個裝置不要重複註冊
	}
	creation, data, err := s.wa.BeginRegistration(pu, webauthn.WithExclusions(exclude))
	if err != nil {
		return nil, err
	}
	if err := s.remember(data, user.ID); err != nil {
		return nil, err
	}
	return creation, nil
}

// FinishRegister 驗證瀏覽器回傳的新憑證並存起來
func (s *PasskeyService) FinishRegister(user *models.User, name string, body []byte) (*models.Passkey, error) {
	if s.wa == nil {
		return nil, ErrPasskeyDisabled
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(body)
	if err != nil {
		return nil, ErrPasskeyFailed
	}
	p, ok := s.take(parsed.Response.CollectedClientData.Challenge)
	if !ok || p.userID != user.ID {
		return nil, ErrPasskeyFailed
	}
	pu, err := s.loadUser(user)
	if err != nil {
		return nil, err
	}
	cred, err := s.wa.CreateCredential(pu, p.data, parsed)
	if err != nil {
		return nil, ErrPasskeyFailed
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "passkey"
	}
	row := &models.Passkey{
		ID:         base64.RawURLEncoding.EncodeToString(cred.ID),
		UserID:     user.ID,
		Name:       name,
		Credential: string(raw),
	}
	if err := s.db.Create(row).Error; err != nil {
		return nil, err
	}
	return row, nil
}

// BeginLogin 回傳給瀏覽器 navigator.credentials.get 的參數（不需要帳號）
func (s *PasskeyService) BeginLogin() (*protocol.CredentialAssertion, error) {
	if s.wa == nil {
		return nil, ErrPasskeyDisabled
	}
	assertion, data, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, err
	}
	if err := s.remember(data, ""); err != nil {
		return nil, err
	}
	return assertion, nil
}

// FinishLogin 驗證簽章，回傳登入的使用者（只認啟用中的帳號）與用的 passkey id，並更新憑證的計數器
func (s *PasskeyService) FinishLogin(body []byte) (*models.User, string, error) {
	if s.wa == nil {
		return nil, "", ErrPasskeyDisabled
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(body)
	if err != nil {
		return nil, "", ErrPasskeyFailed
	}
	p, ok := s.take(parsed.Response.CollectedClientData.Challenge)
	if !ok || p.userID != "" {
		return nil, "", ErrPasskeyFailed
	}
	var pu *passkeyUser
	handler := func(_, userHandle []byte) (webauthn.User, error) {
		var user models.User
		if err := s.db.First(&user, "id = ? AND status = ?", string(userHandle), models.STATUS_ENABLED).Error; err != nil {
			return nil, err
		}
		pu, err = s.loadUser(&user)
		return pu, err
	}
	cred, err := s.wa.ValidateDiscoverableLogin(handler, p.data, parsed)
	if err != nil {
		return nil, "", ErrPasskeyFailed
	}
	// 計數器倒退 = 這把金鑰可能被複製了，拒絕
	if cred.Authenticator.CloneWarning {
		return nil, "", ErrPasskeyFailed
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return nil, "", err
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	res := s.db.Model(&models.Passkey{}).
		Where("id = ? AND user_id = ?", id, pu.user.ID).
		Updates(map[string]any{"credential": string(raw), "last_used_at": time.Now().Unix()})
	if res.Error != nil {
		return nil, "", res.Error
	}
	if res.RowsAffected == 0 { // 驗證途中被刪掉了
		return nil, "", ErrPasskeyFailed
	}
	return pu.user, id, nil
}

func (s *PasskeyService) List(userID string) ([]models.Passkey, error) {
	var rows []models.Passkey
	err := s.db.Where("user_id = ?", userID).Order("created_at").Find(&rows).Error
	return rows, err
}

func (s *PasskeyService) Delete(userID, id string) error {
	res := s.db.Where("id = ? AND user_id = ?", id, userID).Delete(&models.Passkey{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
