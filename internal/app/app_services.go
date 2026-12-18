package app

import (
	"log"

	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/scheduler"
	"github.com/q90016200/scheduler-go/internal/services"
	"gorm.io/gorm"
)

type AppServices struct {
	TaskServices            *services.TaskService
	AuthService             *services.AuthService
	TaskExecutionLogService *services.TaskExecutionLogService
	UserService             *services.UserService
	MFAService              *services.MFAService
	AllowedTargetService    *services.AllowedTargetService
	PasskeyService          *services.PasskeyService
}

func NewAppServices(db *gorm.DB, cronScheduler *scheduler.CronScheduler) *AppServices {
	passkeys, err := services.NewPasskeyService(db, config.AppConfig.WebAuthnRPID, config.AppConfig.WebAuthnOrigins)
	if err != nil {
		log.Fatalf("%v", err) // 設定錯了就停，不要靜靜地關掉 passkey
	}
	return &AppServices{
		PasskeyService:          passkeys,
		TaskServices:            services.NewTaskService(db, cronScheduler),
		AuthService:             services.NewAuthService(db),
		TaskExecutionLogService: services.NewTaskExecutionLogService(db),
		UserService:             services.NewUserService(db),
		MFAService:              services.NewMFAService(db),
		AllowedTargetService:    services.NewAllowedTargetService(db),
	}
}
