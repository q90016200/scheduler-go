package models

const EXEC_STATUS_SUCCESS = "success"
const EXEC_STATUS_FAILED = "failed"

// TaskExecutionLog 任務執行紀錄 (task_execution_logs)。
// 索引（每次執行都會寫入，所以刻意精簡；在大表上 CREATE INDEX 會鎖表，請離峰執行 cmd/migrate）：
//   - idx_exec_logs_task_started (task_id, started_at)：單任務紀錄列表（依 started_at 倒序）、任務統計與 recent_results
//     （source/is_final_attempt 在同一任務的連續區段內過濾）、刪任務時 FK CASCADE 的子表掃描。取代舊的單欄 task_id 與 partial idx_exec_logs_cron_final
//   - started_at：全站紀錄列表排序；created_at：每日保留期清除；idx_exec_logs_stats：全站儀表板 24h 聚合
//   - run_id：依觸發查全部 attempt；idx_exec_logs_batch：只有「立即執行」才有 batch_id，partial 避免 cron 每筆都寫一份空字串索引項
type TaskExecutionLog struct {
	ID         string `json:"id" gorm:"column:id;primaryKey;size:20"`
	TaskID     string `json:"task_id" gorm:"column:task_id;size:20;index:idx_exec_logs_task_started,priority:1"`
	Status     string `json:"status" gorm:"column:status;size:10"` // 'success', 'failed'
	StartedAt  int64  `json:"started_at" gorm:"column:started_at;index;index:idx_exec_logs_task_started,priority:2"`
	FinishedAt int64  `json:"finished_at" gorm:"column:finished_at"`
	// DurationMs 單次嘗試的實際耗時（單調時鐘，不含寫紀錄）；nullable 且沒有預設值，大表 ADD COLUMN 才是瞬間完成，舊資料維持 NULL
	DurationMs *int64 `json:"duration_ms" gorm:"column:duration_ms"`
	Output     string `json:"output" gorm:"column:output;type:jsonb"`
	ErrMessage string `json:"error_message" gorm:"column:error_message"`
	CreatedAt  int64  `json:"created_at" gorm:"column:created_at;autoCreateTime;<-:create;index;index:idx_exec_logs_stats,priority:3"`
	Task       *Task  `json:"task,omitempty" gorm:"foreignKey:TaskID;references:ID;constraint:OnDelete:CASCADE"`

	Source         string `json:"source" gorm:"column:source;size:10;index:idx_exec_logs_stats,priority:1"`               // "cron" / "manual"
	BatchID        string `json:"batch_id" gorm:"column:batch_id;size:20;index:idx_exec_logs_batch,where:batch_id <> ''"` // 「立即執行」批次 id，cron 來源為空字串
	RunID          string `json:"run_id" gorm:"column:run_id;size:20;index"`                                              // 一次觸發（含所有重試）共用的 id，cron 與立即執行都有；舊資料為空字串
	AttemptNumber  int    `json:"attempt_number" gorm:"column:attempt_number"`                                            // 第幾次嘗試，第一次是 1
	IsFinalAttempt bool   `json:"is_final_attempt" gorm:"column:is_final_attempt;index:idx_exec_logs_stats,priority:2"`   // 這次觸發（含所有重試）的最後一筆記錄
}

const (
	SOURCE_CRON   = "cron"
	SOURCE_MANUAL = "manual"
)

// TaskStats 任務執行儀表板小面板；只採計 source=cron AND is_final_attempt=true 的紀錄，
// 排除立即執行的手動測試與重試中間過程，避免統計失真
type TaskStats struct {
	SuccessRate30d   float64  `json:"success_rate_30d"`    // 近 30 天成功率（百分比），無資料時為 0
	AvgDurationMs30d *float64 `json:"avg_duration_ms_30d"` // 近 30 天平均耗時（毫秒）；只計有 duration_ms 的紀錄，沒有則為 null
	RecentFailCount  int      `json:"recent_fail_count"`   // 最近 10 次中失敗幾次
}

// DashboardFailingTask 全站儀表板「近 24 小時失敗 Top 5」的任務摘要列
type DashboardFailingTask struct {
	TaskID    string `json:"task_id"`
	TaskName  string `json:"task_name"`
	FailCount int    `json:"fail_count"`
}

// DashboardTaskRef 全站儀表板「目前連續失敗中」的任務摘要列，用不到失敗次數
type DashboardTaskRef struct {
	TaskID   string `json:"task_id"`
	TaskName string `json:"task_name"`
}

// DashboardStats 全站儀表板；統計口徑同 TaskStats，只採計 source=cron AND is_final_attempt=true 的紀錄
type DashboardStats struct {
	TotalTasksEnabled  int64                  `json:"total_tasks_enabled"`
	TotalTasksDisabled int64                  `json:"total_tasks_disabled"`
	Executions24h      int64                  `json:"executions_24h"`
	SuccessRate24h     float64                `json:"success_rate_24h"` // 無資料時為 0
	TopFailingTasks24h []DashboardFailingTask `json:"top_failing_tasks_24h"`
	CurrentlyFailing   []DashboardTaskRef     `json:"currently_failing"`
}
