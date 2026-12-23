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
	if err := convertActorIDsToNames(db); err != nil {
		log.Fatalf("Failed to convert created_by/updated_by: %v", err)
	}
	if err := dropNotifyChannelColumns(db); err != nil {
		log.Fatalf("Failed to migrate notify columns: %v", err)
	}
	if err := dropObsoleteExecLogIndexes(db); err != nil {
		log.Fatalf("Failed to drop obsolete indexes: %v", err)
	}
	fmt.Println("Database migrations completed.")
}

// convertActorIDsToNames 舊版把使用者 id 寫進 created_by/updated_by，改成使用者名稱。
// 找不到對應使用者的值保持原樣；重跑沒有東西可改。用 Exec 下 SQL，不會動到 updated_at
func convertActorIDsToNames(db *gorm.DB) error {
	for _, table := range []string{"tasks", "task_groups"} {
		for _, col := range []string{"created_by", "updated_by"} {
			sql := fmt.Sprintf("UPDATE %[1]s t SET %[2]s = u.user_name FROM users u WHERE t.%[2]s = u.id", table, col)
			if err := db.Exec(sql).Error; err != nil {
				return err
			}
		}
	}
	return nil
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
