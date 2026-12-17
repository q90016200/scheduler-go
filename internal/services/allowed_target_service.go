package services

import (
	"errors"
	"fmt"

	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/ssrf"
	"gorm.io/gorm"
)

// ErrInvalidTarget 任務的 endpoint 格式錯誤或不在允許清單上（controller 回 400，訊息直接給使用者看）
var ErrInvalidTarget = errors.New("invalid target")

type targetError struct{ error }

func (targetError) Is(target error) bool { return target == ErrInvalidTarget }

// ErrInvalidPattern 清單項目格式錯誤
var ErrInvalidPattern = errors.New("invalid pattern")

type AllowedTargetService struct {
	db *gorm.DB
}

func NewAllowedTargetService(db *gorm.DB) *AllowedTargetService {
	return &AllowedTargetService{db: db}
}

func (s *AllowedTargetService) List() ([]models.AllowedTarget, error) {
	var rows []models.AllowedTarget
	err := s.db.Order("pattern").Find(&rows).Error
	return rows, err
}

func (s *AllowedTargetService) Create(req models.CreateAllowedTargetReq, createdBy string) (*models.AllowedTarget, error) {
	pattern, err := ssrf.NormalizePattern(req.Pattern)
	if err != nil {
		return nil, fmt.Errorf("%w：%v", ErrInvalidPattern, err)
	}
	row := &models.AllowedTarget{Pattern: pattern, Note: req.Note, CreatedBy: createdBy}
	if err := s.db.Create(row).Error; err != nil {
		return nil, err
	}
	return row, s.Reload()
}

func (s *AllowedTargetService) Delete(id string) error {
	res := s.db.Where("id = ?", id).Delete(&models.AllowedTarget{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return s.Reload()
}

// Reload 從 DB 重新載入清單到 ssrf（啟動時、每次改動後呼叫）。
// ponytail: 存在記憶體，只有這個服務會改清單；本服務只能跑一台，所以不需要跨程序同步
func (s *AllowedTargetService) Reload() error {
	var patterns []string
	if err := s.db.Model(&models.AllowedTarget{}).Pluck("pattern", &patterns).Error; err != nil {
		return err
	}
	return ssrf.SetAllowlist(patterns)
}
