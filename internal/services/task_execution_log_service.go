package services

import (
	"time"

	"github.com/q90016200/scheduler-go/internal/models"
	"gorm.io/gorm"
)

type TaskExecutionLogService struct {
	db *gorm.DB
}

func NewTaskExecutionLogService(db *gorm.DB) *TaskExecutionLogService {
	return &TaskExecutionLogService{db: db}
}

// listExecutionLogsSortableFields 排序欄位白名單，理由同 task_service.go 的 listTasksSortableFields
var listExecutionLogsSortableFields = map[string]bool{
	"started_at": true,
}

// LogFilter ListLogs 的篩選條件，欄位留空代表不篩
type LogFilter struct {
	TaskID, TaskName, GroupID, Status string
	Source                            string // cron / manual
	RunID                             string // 某次觸發（含重試）的全部 attempt
	FinalOnly                         bool   // 只要每次觸發的最後一筆
}

// ListLogs 依 task_id/task_name/group_id/status/source/run_id/final_only 篩選（可留空查全部），預設依開始時間新到舊排序，limit/offset 分頁
func (s *TaskExecutionLogService) ListLogs(f LogFilter, sortField, sortOrder string, limit, offset int) ([]models.TaskExecutionLog, int64, error) {
	var logs []models.TaskExecutionLog
	query := s.db.Model(&models.TaskExecutionLog{})
	if f.TaskID != "" {
		query = query.Where("task_execution_logs.task_id = ?", f.TaskID)
	}
	if f.Status != "" {
		query = query.Where("task_execution_logs.status = ?", f.Status)
	}
	if f.Source != "" {
		query = query.Where("task_execution_logs.source = ?", f.Source)
	}
	if f.RunID != "" {
		query = query.Where("task_execution_logs.run_id = ?", f.RunID)
	}
	if f.FinalOnly {
		query = query.Where("task_execution_logs.is_final_attempt = ?", true)
	}
	if f.TaskName != "" || f.GroupID != "" {
		query = query.Joins("JOIN tasks ON tasks.id = task_execution_logs.task_id")
		if f.TaskName != "" {
			query = query.Where("tasks.name ILIKE ?", "%"+f.TaskName+"%")
		}
		if f.GroupID != "" {
			query = query.Where("tasks.group_id = ?", f.GroupID)
		}
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	field, dir := "started_at", "DESC"
	if f.RunID != "" { // 看某次觸發的重試過程：依嘗試順序
		field, dir = "attempt_number", "ASC"
	}
	order := orderBy("task_execution_logs", listExecutionLogsSortableFields, sortField, sortOrder, field, dir)
	err := query.Preload("Task.Group").Order(order).Limit(limit).Offset(offset).Find(&logs).Error
	return logs, total, err
}

func (s *TaskExecutionLogService) GetLog(id string) (*models.TaskExecutionLog, error) {
	var l models.TaskExecutionLog
	err := s.db.Preload("Task.Group").First(&l, "id = ?", id).Error
	return &l, err
}

// countStats 一次查詢同時取得符合篩選條件的總筆數與成功筆數（用 FILTER 取代兩條獨立的 COUNT 查詢）
type countStats struct {
	Total   int64
	Success int64
}

// scanCountStats 對傳入的 query（已套用篩選條件）套用 total/success 兩個聚合欄位
func scanCountStats(query *gorm.DB) (total, success int64, err error) {
	var cs countStats
	err = query.Select("COUNT(*) AS total, COUNT(*) FILTER (WHERE status = ?) AS success", models.EXEC_STATUS_SUCCESS).
		Scan(&cs).Error
	return cs.Total, cs.Success, err
}

// dashboardStatsQuery 統計口徑：只採計排程自動觸發、且是這次觸發最終結果的紀錄，
// 排除立即執行的手動測試與重試中間過程，避免統計失真；不鎖定單一 task_id
func (s *TaskExecutionLogService) dashboardStatsQuery() *gorm.DB {
	return s.db.Model(&models.TaskExecutionLog{}).
		Where("source = ? AND is_final_attempt = ?", models.SOURCE_CRON, true)
}

// taskStatsQuery 統計口徑同 dashboardStatsQuery，多鎖定單一 task_id
func (s *TaskExecutionLogService) taskStatsQuery(taskID string) *gorm.DB {
	return s.dashboardStatsQuery().Where("task_id = ?", taskID)
}

// GetTaskStats 任務執行儀表板小面板：近 30 天（依 started_at，走 (task_id, started_at) 索引）成功率／平均耗時，即時 SQL 聚合，不做 cache
func (s *TaskExecutionLogService) GetTaskStats(taskID string) (*models.TaskStats, error) {
	cutoff := time.Now().AddDate(0, 0, -30).Unix()

	// 成功率與平均耗時合成一次掃描（原本兩條查詢各掃一遍近 30 天的列）
	var agg struct {
		Total, Success int64
		AvgMs          float64
	}
	if err := s.taskStatsQuery(taskID).Where("started_at >= ?", cutoff).
		Select("COUNT(*) AS total, COUNT(*) FILTER (WHERE status = ?) AS success, COALESCE(AVG((finished_at - started_at) * 1000), 0) AS avg_ms", models.EXEC_STATUS_SUCCESS).
		Scan(&agg).Error; err != nil {
		return nil, err
	}
	total30d, success30d, avgDurationMs := agg.Total, agg.Success, agg.AvgMs

	var recentStatuses []string
	if err := s.taskStatsQuery(taskID).Order("started_at DESC").Limit(10).
		Pluck("status", &recentStatuses).Error; err != nil {
		return nil, err
	}
	recentFailCount := 0
	for _, st := range recentStatuses {
		if st == models.EXEC_STATUS_FAILED {
			recentFailCount++
		}
	}

	stats := &models.TaskStats{AvgDurationMs30d: avgDurationMs, RecentFailCount: recentFailCount}
	if total30d > 0 {
		stats.SuccessRate30d = float64(success30d) / float64(total30d) * 100
	}
	return stats, nil
}

// GetDashboardStats 全站儀表板：任務啟用/停用數、近 24 小時執行次數與成功率、
// 近 24 小時失敗 Top 5 任務、目前連續失敗中的任務，即時 SQL 聚合，不做 cache
func (s *TaskExecutionLogService) GetDashboardStats() (*models.DashboardStats, error) {
	cutoff := time.Now().Add(-24 * time.Hour).Unix()

	var statusCounts []struct {
		Status string
		N      int64
	}
	if err := s.db.Model(&models.Task{}).Select("status, COUNT(*) AS n").Group("status").Scan(&statusCounts).Error; err != nil {
		return nil, err
	}
	var enabled, disabled int64
	for _, sc := range statusCounts {
		switch sc.Status {
		case models.STATUS_ENABLED:
			enabled = sc.N
		case models.STATUS_DISABLED:
			disabled = sc.N
		}
	}

	total24h, success24h, err := scanCountStats(s.dashboardStatsQuery().Where("created_at >= ?", cutoff))
	if err != nil {
		return nil, err
	}

	topFailing := []models.DashboardFailingTask{} // 非 nil：沒資料時 JSON 是 [] 不是 null
	if err := s.dashboardStatsQuery().
		Joins("JOIN tasks ON tasks.id = task_execution_logs.task_id").
		Where("task_execution_logs.created_at >= ? AND task_execution_logs.status = ?", cutoff, models.EXEC_STATUS_FAILED).
		Group("tasks.id, tasks.name").
		Select("tasks.id AS task_id, tasks.name AS task_name, COUNT(*) AS fail_count").
		Order("fail_count DESC").
		Limit(5).
		Scan(&topFailing).Error; err != nil {
		return nil, err
	}

	currentlyFailing := []models.DashboardTaskRef{}
	if err := s.db.Model(&models.Task{}).
		Where("consecutive_failures > 0").
		Select("id AS task_id, name AS task_name").
		Scan(&currentlyFailing).Error; err != nil {
		return nil, err
	}

	stats := &models.DashboardStats{
		TotalTasksEnabled:  enabled,
		TotalTasksDisabled: disabled,
		Executions24h:      total24h,
		TopFailingTasks24h: topFailing,
		CurrentlyFailing:   currentlyFailing,
	}
	if total24h > 0 {
		stats.SuccessRate24h = float64(success24h) / float64(total24h) * 100
	}
	return stats, nil
}
