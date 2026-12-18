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
