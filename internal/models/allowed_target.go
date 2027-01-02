package models

import "strings"

// AllowedTarget 排程任務可以連線的目標（見 internal/ssrf）。只有管理員能改
type AllowedTarget struct {
	ID        uint   `json:"id" gorm:"primaryKey"`
	Pattern   string `json:"pattern" gorm:"size:255;not null;uniqueIndex"`
	Note      string `json:"note" gorm:"size:255"`
	CreatedBy string `json:"created_by" gorm:"size:20"` // 使用者名稱
	CreatedAt int64  `json:"created_at" gorm:"autoCreateTime"`
	TaskCount int    `json:"task_count" gorm:"-"` // 有多少任務的 endpoint 主機被這條規則涵蓋（列表時計算，不查 DNS）
}

// BlockedTask endpoint 不在允許清單上的任務摘要
type BlockedTask struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// CheckTargetReq 即時檢查某個 endpoint 是否在允許清單上
type CheckTargetReq struct {
	Type     string `json:"type" validate:"required,oneof=http rpc"`
	Endpoint string `json:"endpoint" validate:"required"`
}

// Trim 見 CreateTaskReq.Trim
func (r *CheckTargetReq) Trim() { r.Endpoint = strings.TrimSpace(r.Endpoint) }

type CreateAllowedTargetReq struct {
	Pattern string `json:"pattern" validate:"required,max=255"`
	Note    string `json:"note" validate:"max=255"`
}
