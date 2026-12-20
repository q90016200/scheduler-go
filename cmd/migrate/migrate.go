package main

import (
	"fmt"
	"log"

	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/database"
	"github.com/q90016200/scheduler-go/internal/models"
	"gorm.io/gorm"
)

func main() {
	// 載入配置
	config.LoadConfig()

	// 初始化資料庫
	db, err := database.InitializeDB()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}

	// 執行遷移
	fmt.Println("Running database migrations...")
	err = db.AutoMigrate(&models.User{}, &models.Session{}, &models.UserTOTP{}, &models.RecoveryCode{}, &models.AllowedTarget{}, &models.UserInvite{}, &models.Passkey{}, &models.Task{}, &models.TaskGroup{}, &models.TaskExecutionLog{})
	if err != nil {
		log.Fatalf("Failed to migrate database: %v", err)
	}
	if err := dropNotifyChannelColumns(db); err != nil {
		log.Fatalf("Failed to migrate notify columns: %v", err)
	}
	if err := dropObsoleteExecLogIndexes(db); err != nil {
		log.Fatalf("Failed to drop obsolete indexes: %v", err)
	}
	fmt.Println("Database migrations completed.")
}

// dropNotifyChannelColumns 通知只剩 Telegram，拿掉每個任務的 notify_telegram/notify_slack 勾選，
// 改成 notify_fail_threshold > 0 就通知。原本沒勾 Telegram 的任務先把門檻歸零，維持「不會收到通知」。
// 欄位刪掉後再跑就直接略過，所以只會執行一次。
func dropNotifyChannelColumns(db *gorm.DB) error {
	m := db.Migrator()
	if !m.HasColumn(&models.Task{}, "notify_telegram") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE tasks SET notify_fail_threshold = 0 WHERE notify_telegram = false").Error; err != nil {
			return err
		}
		for _, col := range []string{"notify_telegram", "notify_slack"} {
			if tx.Migrator().HasColumn(&models.Task{}, col) {
				if err := tx.Migrator().DropColumn(&models.Task{}, col); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// dropObsoleteExecLogIndexes AutoMigrate 不會刪舊索引。task_execution_logs 的索引調整後，下列舊索引已被取代：
//   - idx_task_execution_logs_task_id：被 idx_exec_logs_task_started (task_id, started_at) 涵蓋
//   - idx_exec_logs_cron_final：partial index，量測顯示 (task_id, started_at) 已足夠，且它最大（約 124MB）、每筆 cron 寫入都要維護
//   - idx_task_execution_logs_batch_id：cron 的 batch_id 全是空字串，改成 partial idx_exec_logs_batch
//
// DROP INDEX IF EXISTS 冪等；新索引由前面的 AutoMigrate 先建好，所以刪除期間查詢不會沒有索引可用。
// 注意：AutoMigrate 在大表上建新索引（CREATE INDEX，非 CONCURRENTLY）會鎖寫入，請離峰執行
func dropObsoleteExecLogIndexes(db *gorm.DB) error {
	for _, idx := range []string{"idx_task_execution_logs_task_id", "idx_exec_logs_cron_final", "idx_task_execution_logs_batch_id"} {
		if err := db.Exec("DROP INDEX IF EXISTS " + idx).Error; err != nil {
			return err
		}
	}
	return nil
}
