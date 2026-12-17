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

// Session 伺服器端登入狀態。cookie 只放隨機 token，這裡存它的 SHA-256（DB 外洩也拿不到可用的 cookie）
type Session struct {
	ID        string `gorm:"primaryKey;size:64"`
	UserID    string `gorm:"size:20;not null;index"`
	User      User   `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	ExpiresAt int64  `gorm:"not null;index"`
	IP        string `gorm:"size:64"`
	UserAgent string `gorm:"size:255"`
	CreatedAt int64  `gorm:"autoCreateTime"`
}

// 密碼長度：bcrypt 只吃前 72 bytes，超過的部分會被忽略，所以直接擋掉
type CreateUserReq struct {
	UserName string `json:"user_name" validate:"required,max=20"`
	Password string `json:"password" validate:"required,min=10,max=72"`
	Status   string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	IsAdmin  bool   `json:"is_admin"`
}

// UpdateUserReq Password 留空代表不更改密碼
type UpdateUserReq struct {
	UserName string `json:"user_name" validate:"required,max=20"`
	Password string `json:"password" validate:"omitempty,min=10,max=72"`
	Status   string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	IsAdmin  bool   `json:"is_admin"`
}

type UpdateUserStatusReq struct {
	Status string `json:"status" validate:"required,oneof=enabled disabled"`
}

type ChangePasswordReq struct {
	OldPassword string `json:"old_password" validate:"required"`
	NewPassword string `json:"new_password" validate:"required,min=10,max=72"`
}
