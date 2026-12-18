package services

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"gorm.io/gorm/clause"
	"image/png"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/models"
	"gorm.io/gorm"
)

// ErrInvalidMFACode 驗證碼錯誤、已用過、或沒有待確認的綁定
var ErrInvalidMFACode = errors.New("驗證碼錯誤")

// ErrAlreadyEnrolled 「第一次綁定」的 session，但這個帳號其實已經綁好了。
// 會發生在：有人在使用者綁定前用密碼登入、留著那個 session，等使用者綁好後再拿來重綁蓋掉 → 一律拒絕
var ErrAlreadyEnrolled = errors.New("這個帳號已經綁定兩步驟驗證，請重新登入")

const (
	totpIssuer        = "schedule-go"
	totpPeriod        = 30
	totpSkew          = 1 // 前後各容許 1 個時間片段（±30 秒），吸收手機時間誤差
	recoveryCodeCount = 10
)

var totpOpts = totp.ValidateOpts{Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}

type MFAService struct {
	db  *gorm.DB
	now func() time.Time
}

func NewMFAService(db *gorm.DB) *MFAService {
	return &MFAService{db: db, now: time.Now}
}

// EnrollInfo 給前端顯示 QR code 與手動輸入用的 secret
type EnrollInfo struct {
	Secret     string `json:"secret"`
	OtpauthURL string `json:"otpauth_url"`
	QRCode     string `json:"qr_code"` // data:image/png;base64,...
}

// HasTOTP 這個使用者是否已綁定 2FA
func (s *MFAService) HasTOTP(userID string) (bool, error) {
	var n int64
	err := s.db.Model(&models.UserTOTP{}).Where("user_id = ?", userID).Count(&n).Error
	return n > 0, err
}

// StartEnroll 產生新的 secret，加密後暫存在 session 上，等使用者輸入一次驗證碼確認
func (s *MFAService) StartEnroll(sess *models.Session) (*EnrollInfo, error) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: totpIssuer, AccountName: sess.User.UserName})
	if err != nil {
		return nil, err
	}
	enc, err := encryptSecret(key.Secret())
	if err != nil {
		return nil, err
	}
	if err := s.db.Model(&models.Session{}).Where("id = ?", sess.ID).Update("pending_totp", enc).Error; err != nil {
		return nil, err
	}
	img, err := key.Image(200, 200)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return &EnrollInfo{
		Secret:     key.Secret(),
		OtpauthURL: key.URL(),
		QRCode:     "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()),
	}, nil
}

// ConfirmEnroll 用驗證碼確認 session 上暫存的 secret；成功就（取代舊的）寫進 user_totps，
// 並重新產生一組備用碼回傳（只會顯示這一次）
func (s *MFAService) ConfirmEnroll(sess *models.Session, code string) ([]string, error) {
	if sess.PendingTOTP == "" {
		return nil, ErrInvalidMFACode
	}
	secret, err := decryptSecret(sess.PendingTOTP)
	if err != nil {
		return nil, err
	}
	step, ok := matchTOTP(secret, code, s.now())
	if !ok {
		return nil, ErrInvalidMFACode
	}
	var codes []string
	err = s.db.Transaction(func(tx *gorm.DB) error {
		// 鎖住這個使用者，兩個 session 同時綁定時只會有一個先看到「還沒綁」
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&models.User{}, "id = ?", sess.UserID).Error; err != nil {
			return err
		}
		if sess.MFAState == models.MFA_NEED_ENROLL {
			var n int64
			if err := tx.Model(&models.UserTOTP{}).Where("user_id = ?", sess.UserID).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return ErrAlreadyEnrolled
			}
		}
		// 綁定（或換手機）成功：其他裝置的登入全部作廢，包含綁定前用密碼拿到、還沒用掉的半登入 session
		if err := tx.Where("user_id = ? AND id <> ?", sess.UserID, sess.ID).Delete(&models.Session{}).Error; err != nil {
			return err
		}
		row := models.UserTOTP{UserID: sess.UserID, SecretEnc: sess.PendingTOTP, LastUsedStep: step}
		if err := tx.Where("user_id = ?", sess.UserID).Delete(&models.UserTOTP{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.Session{}).Where("id = ?", sess.ID).Update("pending_totp", "").Error; err != nil {
			return err
		}
		codes, err = replaceRecoveryCodes(tx, sess.UserID)
		return err
	})
	return codes, err
}

// Verify 驗證 6 位數 TOTP 或備用碼。TOTP 同一個時間片段只能用一次；備用碼用過就作廢。
// recovery 回報這次是不是用備用碼通過的（呼叫端要發安全通知）
func (s *MFAService) Verify(userID, code string) (recovery bool, err error) {
	code = strings.TrimSpace(code)
	if len(code) == 6 && isDigits(code) {
		return false, s.verifyTOTP(userID, code)
	}
	err = s.useRecoveryCode(userID, code)
	return err == nil, err
}

func (s *MFAService) verifyTOTP(userID, code string) error {
	var row models.UserTOTP
	if err := s.db.First(&row, "user_id = ?", userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrInvalidMFACode
		}
		return err
	}
	secret, err := decryptSecret(row.SecretEnc)
	if err != nil {
		return err
	}
	step, ok := matchTOTP(secret, code, s.now())
	if !ok {
		return ErrInvalidMFACode
	}
	// 條件式更新：兩個請求同時拿同一組碼來，只有一個會更新成功
	res := s.db.Model(&models.UserTOTP{}).
		Where("user_id = ? AND last_used_step < ?", userID, step).
		Update("last_used_step", step)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrInvalidMFACode // 這組碼已經用過
	}
	return nil
}

func (s *MFAService) useRecoveryCode(userID, code string) error {
	now := s.now().Unix()
	res := s.db.Model(&models.RecoveryCode{}).
		Where("user_id = ? AND code_hash = ? AND used_at IS NULL", userID, hashRecoveryCode(code)).
		Update("used_at", now)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrInvalidMFACode
	}
	return nil
}

// RegenerateRecoveryCodes 作廢舊的備用碼，產生新的一組
func (s *MFAService) RegenerateRecoveryCodes(userID string) ([]string, error) {
	var codes []string
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var err error
		codes, err = replaceRecoveryCodes(tx, userID)
		return err
	})
	return codes, err
}

// RecoveryCodesLeft 還沒用過的備用碼數量
func (s *MFAService) RecoveryCodesLeft(userID string) (int64, error) {
	var n int64
	err := s.db.Model(&models.RecoveryCode{}).Where("user_id = ? AND used_at IS NULL", userID).Count(&n).Error
	return n, err
}

// Reset 管理員/CLI 救援用：清掉 2FA、備用碼與所有 session，下次登入要重新綁定
func (s *MFAService) Reset(userID string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		// passkey 也一起清：手機掉了，上面的 passkey 也該失效
		for _, m := range []any{&models.UserTOTP{}, &models.RecoveryCode{}, &models.Passkey{}, &models.Session{}} {
			if err := tx.Where("user_id = ?", userID).Delete(m).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func replaceRecoveryCodes(tx *gorm.DB, userID string) ([]string, error) {
	if err := tx.Where("user_id = ?", userID).Delete(&models.RecoveryCode{}).Error; err != nil {
		return nil, err
	}
	codes := make([]string, recoveryCodeCount)
	rows := make([]models.RecoveryCode, recoveryCodeCount)
	for i := range codes {
		codes[i] = newRecoveryCode()
		rows[i] = models.RecoveryCode{UserID: userID, CodeHash: hashRecoveryCode(codes[i])}
	}
	return codes, tx.Create(&rows).Error
}

// matchTOTP 在 ±totpSkew 個時間片段內比對驗證碼，回傳對上的時間片段編號（用來防重放）
func matchTOTP(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	base := now.Unix() / totpPeriod
	for d := int64(-totpSkew); d <= totpSkew; d++ {
		step := base + d
		want, err := totp.GenerateCodeCustom(secret, time.Unix(step*totpPeriod, 0), totpOpts)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// 備用碼：10 個 base32 字元（50 bits 亂數，沒有容易看錯的 0/1），顯示成 xxxxx-xxxxx；比對時忽略大小寫、空白與 -
func newRecoveryCode() string {
	t := strings.ToLower(rand.Text())
	return t[:5] + "-" + t[5:10]
}

func normalizeRecoveryCode(code string) string {
	code = strings.ToLower(code)
	return strings.NewReplacer("-", "", " ", "").Replace(code)
}

func hashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(normalizeRecoveryCode(code)))
	return base64.RawStdEncoding.EncodeToString(sum[:])
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// mfaKey 從 APP_SECRET 用 HKDF 推導 AES-256 金鑰；換 APP_SECRET 等於所有人的 2FA 都失效
func mfaKey() ([]byte, error) {
	return hkdf.Key(sha256.New, []byte(config.AppConfig.AppSecret), nil, "schedule-go totp secret", 32)
}

func encryptSecret(plain string) (string, error) {
	key, err := mfaKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nil, nil, []byte(plain), nil)), nil
}

func decryptSecret(enc string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	key, err := mfaKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, nil, raw, nil)
	return string(plain), err
}
