package models

type User struct {
	ID        string `json:"id" gorm:"primaryKey;size:20"`
	UserName  string `json:"user_name" gorm:"unique;size:20"`
	Password  string `json:"-" gorm:"size:100;not null"`
	IsAdmin   bool   `json:"is_admin" gorm:"not null;default:false"`
	CreatedAt int64  `json:"created_at" gorm:"autoCreateTime;<-:create"`
	UpdatedAt int64  `json:"updated_at" gorm:"autoUpdateTime"`
	Status    string `json:"status" gorm:"column:status;size:10;index:idx_status"` // 用戶狀態 ('enabled', 'disabled')
}

// Session.MFAState：密碼對了以後，還要過兩步驟驗證才是 MFA_OK；只有 MFA_OK 的 session 能用一般 API
const (
	MFA_OK          = "ok"          // 完整登入
	MFA_NEED_VERIFY = "need_mfa"    // 已綁定 2FA，等輸入驗證碼
	MFA_NEED_ENROLL = "need_enroll" // 還沒綁定 2FA，只能去綁定
)

// Session 伺服器端登入狀態。cookie 只放隨機 token，這裡存它的 SHA-256（DB 外洩也拿不到可用的 cookie）
type Session struct {
	ID       string `gorm:"primaryKey;size:64"`
	UserID   string `gorm:"size:20;not null;index"`
	User     User   `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	MFAState string `gorm:"size:16;not null;default:''"`
	// PendingTOTP 綁定中、還沒用驗證碼確認的 TOTP secret（加密後）；確認成功才寫進 user_totps
	PendingTOTP string `gorm:"size:255"`
	ExpiresAt   int64  `gorm:"not null;index"`
	IP          string `gorm:"size:64"`
	UserAgent   string `gorm:"size:255"`
	CreatedAt   int64  `gorm:"autoCreateTime"`
}

// UserTOTP 已確認綁定的 TOTP。SecretEnc 是 AES-GCM 加密後的 secret（金鑰由 APP_SECRET 推導）；
// LastUsedStep 記最後一次成功用掉的時間片段，同一組驗證碼不能用兩次
type UserTOTP struct {
	UserID       string `gorm:"primaryKey;size:20"`
	User         User   `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	SecretEnc    string `gorm:"size:255;not null"`
	LastUsedStep int64  `gorm:"not null;default:0"`
	CreatedAt    int64  `gorm:"autoCreateTime"`
}

// RecoveryCode 備用碼，只存 SHA-256；用過就填 UsedAt
type RecoveryCode struct {
	ID       uint   `gorm:"primaryKey"`
	UserID   string `gorm:"size:20;not null;index"`
	User     User   `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	CodeHash string `gorm:"size:64;not null"`
	UsedAt   *int64
}

// 密碼長度：bcrypt 只吃前 72 bytes，超過的部分會被忽略，所以直接擋掉
type CreateUserReq struct {
	UserName string `json:"user_name" validate:"required,max=20"`
	Password string `json:"password" validate:"required,min=10,max=72"`
	Status   string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	IsAdmin  bool   `json:"is_admin"`
}

// Passkey 使用者的 passkey（WebAuthn 憑證）。用它登入 = 密碼 + 兩步驟驗證都免了（本身就要求裝置解鎖）
type Passkey struct {
	ID         string `json:"id" gorm:"primaryKey;size:1400"` // 憑證 ID（base64url）
	UserID     string `json:"-" gorm:"size:20;not null;index"`
	User       User   `json:"-" gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	Name       string `json:"name" gorm:"size:50"`
	Credential string `json:"-" gorm:"type:text;not null"` // webauthn.Credential 的 JSON（公鑰、計數器等）
	CreatedAt  int64  `json:"created_at" gorm:"autoCreateTime"`
	LastUsedAt int64  `json:"last_used_at"`
}

// UserInvite 邀請連結：管理員先決定帳號名稱與角色，對方用連結自己設密碼、綁 2FA。
// 只存 token 的 hash；24 小時內有效、用一次就刪
type UserInvite struct {
	ID        string `json:"-" gorm:"primaryKey;size:64"` // token 的 SHA-256
	UserName  string `json:"user_name" gorm:"size:20;index"`
	IsAdmin   bool   `json:"is_admin"`
	CreatedBy string `json:"created_by" gorm:"size:20"`
	ExpiresAt int64  `json:"expires_at" gorm:"index"`
	CreatedAt int64  `json:"created_at" gorm:"autoCreateTime"`
}

type CreateInviteReq struct {
	UserName string `json:"user_name" validate:"required,max=20"`
	IsAdmin  bool   `json:"is_admin"`
}

type InviteTokenReq struct {
	Token string `json:"token" validate:"required,max=100"`
}

type AcceptInviteReq struct {
	Token    string `json:"token" validate:"required,max=100"`
	Password string `json:"password" validate:"required,min=10,max=72"`
}

// UpdateUserReq Password 留空代表不更改密碼。
// 沒有 user_name：它是登入帳號，任務的 created_by/updated_by 也存它，所以建立後不能改（請求帶了會被忽略）
type UpdateUserReq struct {
	Password string `json:"password" validate:"omitempty,min=10,max=72"`
	Status   string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	IsAdmin  *bool  `json:"is_admin"` // 省略 = 不變
}

type UpdateUserStatusReq struct {
	Status string `json:"status" validate:"required,oneof=enabled disabled"`
}

type ChangePasswordReq struct {
	OldPassword string `json:"old_password" validate:"required"`
	NewPassword string `json:"new_password" validate:"required,min=10,max=72"`
}

// MFACodeReq 驗證碼：6 位數 TOTP，或備用碼（xxxxx-xxxxx）
type MFACodeReq struct {
	Code string `json:"code" validate:"required,max=20"`
}

// ReauthReq 敏感操作（重新綁定驗證器、重新產生備用碼）要再輸入一次密碼 + 驗證碼
type ReauthReq struct {
	Password string `json:"password" validate:"required"`
	Code     string `json:"code" validate:"required,max=20"`
}
