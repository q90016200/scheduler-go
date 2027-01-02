package models

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"

	"github.com/q90016200/scheduler-go/config"
)

// SignMode 任務的簽名來源；DB 裡的空字串（舊資料）等同 group
const (
	SIGN_MODE_GROUP  = "group"
	SIGN_MODE_CUSTOM = "custom"
	SIGN_MODE_NONE   = "none"
)

// SignConfig http 任務的請求簽名設定，任務與群組共用。Secret 在 DB 是密文，空字串 = 不簽名。
// Template 是要簽的字串，Headers 是簽完要帶的 header（JSON map），可用的代號見 internal/scheduler/sign.go
type SignConfig struct {
	Secret    string `json:"secret,omitempty" gorm:"column:sign_secret;default:''" validate:"max=200"`
	Template  string `json:"template" gorm:"column:sign_template;default:''" validate:"max=500"`
	Algorithm string `json:"algorithm" gorm:"column:sign_algorithm;size:10;default:''" validate:"omitempty,oneof=sha256 sha512"`
	Encoding  string `json:"encoding" gorm:"column:sign_encoding;size:10;default:''" validate:"omitempty,oneof=hex base64"`
	Headers   string `json:"headers" gorm:"column:sign_headers;default:''" validate:"omitempty,json,max=2000"`
}

// MarshalJSON 密鑰（連密文）不離開伺服器
func (c SignConfig) MarshalJSON() ([]byte, error) {
	type plain SignConfig
	p := plain(c)
	if p.Secret != "" {
		p.Secret = HeaderMask
	}
	return json.Marshal(p)
}

// HKDF 的用途字串：同一個 APP_SECRET 各自推導不同的金鑰。改了舊資料就解不開
const (
	signSecretInfo = "schedule-go sign secret"
	totpSecretInfo = "schedule-go totp secret"
)

func EncryptSignSecret(plain string) (string, error) { return encrypt(signSecretInfo, plain) }
func DecryptSignSecret(enc string) (string, error)   { return decrypt(signSecretInfo, enc) }
func EncryptTOTPSecret(plain string) (string, error) { return encrypt(totpSecretInfo, plain) }
func DecryptTOTPSecret(enc string) (string, error)   { return decrypt(totpSecretInfo, enc) }

// newGCM 金鑰由 APP_SECRET 推導；換 APP_SECRET 等於所有 2FA 與簽名密鑰都失效
func newGCM(info string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, []byte(config.AppConfig.AppSecret), nil, info, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func encrypt(info, plain string) (string, error) {
	gcm, err := newGCM(info)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nil, nil, []byte(plain), nil)), nil
}

func decrypt(info, enc string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(info)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, nil, raw, nil)
	return string(plain), err
}
