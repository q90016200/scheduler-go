package models

// AllowedTarget 排程任務可以連線的目標（見 internal/ssrf）。只有管理員能改
type AllowedTarget struct {
	ID        uint   `json:"id" gorm:"primaryKey"`
	Pattern   string `json:"pattern" gorm:"size:255;not null;uniqueIndex"`
	Note      string `json:"note" gorm:"size:255"`
	CreatedBy string `json:"created_by" gorm:"size:20"` // 使用者名稱
	CreatedAt int64  `json:"created_at" gorm:"autoCreateTime"`
}

type CreateAllowedTargetReq struct {
	Pattern string `json:"pattern" validate:"required,max=255"`
	Note    string `json:"note" validate:"max=255"`
}
