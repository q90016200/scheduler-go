package router

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/controllers"
	"github.com/q90016200/scheduler-go/internal/middleware"
	"github.com/q90016200/scheduler-go/pkg/response"
	"gorm.io/gorm"
	"net/http"
	"strings"
)

// SetupRouter 設定所有路由
func SetupRouter(r *gin.Engine, services *app.AppServices, db *gorm.DB) *gin.Engine {
	taskController := controllers.NewTaskController(services)
	authController := controllers.NewAuthController(services)
	execLogController := controllers.NewTaskExecutionLogController(services)
	userController := controllers.NewUserController(services)
	notifyController := controllers.NewNotifyController()
	targetController := controllers.NewAllowedTargetController(services)
	tracing := middleware.OpenTracingMiddleware()

	// IP 白名單擋在最外層（網頁、API 都擋；/healthz 在 middleware 內放行）
	r.Use(middleware.IPAllowlist(config.AppConfig.AllowedClientIPs))

	// 健康檢查給容器/LB 探測用：DB 連得上才回 200。放 /api 外、不掛 tracing，避免探測洗版日誌
	r.GET("/healthz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		sqlDB, err := db.DB()
		if err == nil {
			err = sqlDB.PingContext(ctx)
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unhealthy"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := r.Group("/api")
	api.Use(tracing, middleware.CrossOriginProtection())

	// 不需登入的路由：登入/登出、用邀請連結建立帳號
	authRoutes := api.Group("/auth")
	{
		authRoutes.POST("/login", authController.LoginHandler)
		authRoutes.POST("/logout", authController.LogoutHandler)
		authRoutes.POST("/invite/check", authController.InviteCheckHandler)
		authRoutes.POST("/invite/accept", authController.InviteAcceptHandler)
		authRoutes.GET("/passkey/enabled", authController.PasskeyEnabledHandler)
		authRoutes.POST("/passkey/login/begin", authController.PasskeyLoginBeginHandler)
		authRoutes.POST("/passkey/login/finish", authController.PasskeyLoginFinishHandler)
	}

	// 密碼對了、兩步驟驗證還沒過的 session 也能用（輸入驗證碼、第一次綁定、查狀態）
	partial := api.Group("/auth")
	partial.Use(middleware.RequireSession(services))
	{
		partial.GET("/me", authController.MeHandler)
		partial.POST("/mfa/verify", authController.MFAVerifyHandler)
		partial.POST("/mfa/enroll/start", authController.MFAEnrollStartHandler)
		partial.POST("/mfa/enroll/confirm", authController.MFAEnrollConfirmHandler)
	}

	// 以下全部需要完整登入（密碼 + 兩步驟驗證）
	authed := api.Group("")
	authed.Use(middleware.RequireAuth(services))
	authed.PUT("/auth/password", authController.ChangePasswordHandler)
	authed.POST("/auth/mfa/recovery-codes", authController.RecoveryCodesHandler)
	authed.GET("/auth/passkeys", authController.PasskeyListHandler)
	authed.POST("/auth/passkeys/register/begin", authController.PasskeyRegisterBeginHandler)
	authed.POST("/auth/passkeys/register/finish", authController.PasskeyRegisterFinishHandler)
	authed.DELETE("/auth/passkeys/:id", authController.PasskeyDeleteHandler)

	taskRoutes := authed.Group("/tasks")
	{
		taskRoutes.GET("/", taskController.ListTasksHandler)
		taskRoutes.GET("/:id", taskController.GetTaskHandler)
		taskRoutes.POST("/", taskController.CreateTaskHandler)
		taskRoutes.PUT("/:id", taskController.UpdateTaskHandler)
		taskRoutes.DELETE("/:id", taskController.DeleteTaskHandler)
		taskRoutes.PATCH("/:id/status", taskController.UpdateTaskStatusHandler)
		taskRoutes.GET("/runs/active", taskController.ActiveRunsHandler)
		taskRoutes.POST("/:id/run", taskController.RunTaskHandler)
		taskRoutes.DELETE("/:id/run", taskController.CancelTaskRunHandler)
		taskRoutes.GET("/:id/run/:batch_id", taskController.GetRunBatchHandler)

		taskRoutes.POST("/cron/preview", taskController.CronPreviewHandler)

		taskRoutes.GET("/group/", taskController.ListTaskGroupsHandler)
		taskRoutes.GET("/group/:id", taskController.GetTaskGroupHandler)
		taskRoutes.POST("/group", taskController.CreateTaskGroupHandler)
		taskRoutes.PUT("/group/:id", taskController.UpdateTaskGroupHandler)
		taskRoutes.PATCH("/group/:id/status", taskController.UpdateTaskGroupStatusHandler)
		taskRoutes.DELETE("/group/:id", taskController.DeleteTaskGroupHandler)

		taskRoutes.GET("/logs/", execLogController.ListLogsHandler)
		taskRoutes.GET("/logs/:id", execLogController.GetLogHandler)
		taskRoutes.GET("/:id/stats", execLogController.GetTaskStatsHandler)
	}

	dashboardRoutes := authed.Group("/dashboard")
	{
		dashboardRoutes.GET("/stats", execLogController.GetDashboardStatsHandler)
	}

	notifyRoutes := authed.Group("/notify")
	{
		notifyRoutes.GET("/config", notifyController.GetNotifyConfigHandler)
		notifyRoutes.POST("/test", middleware.RequireAdmin(), notifyController.TestNotifyHandler)
	}

	// 允許目標清單：大家都能看，只有管理員能改
	targetRoutes := authed.Group("/allowed-targets")
	{
		targetRoutes.GET("/", targetController.ListHandler)
		targetRoutes.POST("/check", targetController.CheckHandler)
		targetRoutes.POST("/", middleware.RequireAdmin(), targetController.CreateHandler)
		targetRoutes.DELETE("/:id", middleware.RequireAdmin(), targetController.DeleteHandler)
	}

	// 使用者管理只有管理員能用
	userRoutes := authed.Group("/users")
	userRoutes.Use(middleware.RequireAdmin())
	{
		userRoutes.GET("/", userController.ListUsersHandler)
		userRoutes.GET("/:id", userController.GetUserHandler)
		userRoutes.POST("/", userController.CreateUserHandler)
		userRoutes.PUT("/:id", userController.UpdateUserHandler)
		userRoutes.PATCH("/:id/status", userController.UpdateUserStatusHandler)
		userRoutes.DELETE("/:id", userController.DeleteUserHandler)
		userRoutes.POST("/:id/reset-mfa", userController.ResetMFAHandler)
		userRoutes.POST("/invites", userController.CreateInviteHandler)
		userRoutes.GET("/invites", userController.ListInvitesHandler)
		userRoutes.DELETE("/invites/:id", userController.DeleteInviteHandler)
	}

	// 服務前端建置產物（web/dist），同源部署不需要額外 nginx
	r.GET("/assets/*filepath", serveAsset)
	r.HEAD("/assets/*filepath", serveAsset)
	r.StaticFile("/favicon.svg", "./web/dist/favicon.svg")
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			response.Fail(c, http.StatusNotFound, "not found", nil)
			return
		}
		// index.html 指向帶 hash 的資產檔名，每次都要向伺服器確認，部署後才不會拿到舊版
		c.Header("Cache-Control", "no-cache")
		c.File("./web/dist/index.html")
	})

	return r
}
