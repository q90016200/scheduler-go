package services

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/ssrf"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrBadInput 使用者輸入的問題（endpoint 不在允許清單、headers 用了遮罩值…），controller 回 400，訊息直接給使用者看
var ErrBadInput = errors.New("bad input")

type badInput struct{ error }

func (badInput) Is(target error) bool { return target == ErrBadInput }

// ErrInvalidPattern 清單項目格式錯誤
var ErrInvalidPattern = errors.New("invalid pattern")

type AllowedTargetService struct {
	db       *gorm.DB
	reloadMu sync.Mutex
}

func NewAllowedTargetService(db *gorm.DB) *AllowedTargetService {
	return &AllowedTargetService{db: db}
}

// List 回傳清單（每條帶 task_count：有幾個任務的 endpoint 主機被它涵蓋）與 endpoint 不在清單上的任務。
// 比對不查 DNS；任務量小，直接載入全部任務在記憶體比對
func (s *AllowedTargetService) List() ([]models.AllowedTarget, []models.BlockedTask, error) {
	var rows []models.AllowedTarget
	if err := s.db.Order("pattern").Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	var tasks []models.Task
	if err := s.db.Select("id", "name", "type", "endpoint").Find(&tasks).Error; err != nil {
		return nil, nil, err
	}
	blocked := []models.BlockedTask{}
	for _, t := range tasks {
		host, err := ssrf.TargetHost(t.Type, t.Endpoint)
		if err != nil || !ssrf.LikelyAllowed(host) {
			blocked = append(blocked, models.BlockedTask{ID: t.ID, Name: t.Name})
			continue
		}
		for i := range rows {
			if ssrf.PatternMatches(rows[i].Pattern, host) {
				rows[i].TaskCount++
			}
		}
	}
	return rows, blocked, nil
}

// Check 即時檢查某個 endpoint 能不能用（建任務表單用）。不允許時回原因，允許時回空字串
func (s *AllowedTargetService) Check(ctx context.Context, taskType, endpoint string) (bool, string) {
	if err := checkTaskTarget(ctx, taskType, endpoint, ""); err != nil {
		return false, err.Error()
	}
	return true, ""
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

// Delete 回傳被刪掉的那一條（通知要寫是哪個目標）
func (s *AllowedTargetService) Delete(id string) (*models.AllowedTarget, error) {
	var row models.AllowedTarget
	res := s.db.Clauses(clause.Returning{}).Where("id = ?", id).Delete(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &row, s.Reload()
}

// Reload 從 DB 重新載入清單到 ssrf（啟動時、每次改動後呼叫）。
// ponytail: 存在記憶體，只有這個服務會改清單；本服務只能跑一台，所以不需要跨程序同步
//
// 讀 DB 與套用要在同一把鎖裡：兩個管理員同時改時，先讀到的舊清單才不會最後套用，讓已刪除的目標繼續放行
func (s *AllowedTargetService) Reload() error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	var patterns []string
	if err := s.db.Model(&models.AllowedTarget{}).Pluck("pattern", &patterns).Error; err != nil {
		return err
	}
	return ssrf.SetAllowlist(patterns)
}
