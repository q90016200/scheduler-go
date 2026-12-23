package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/database"
	"github.com/q90016200/scheduler-go/internal/router"
	"github.com/q90016200/scheduler-go/internal/scheduler"
	"github.com/q90016200/scheduler-go/pkg/logger"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	// 載入配置
	config.LoadConfig()

	// 初始化日誌
	logger.Init("logs/app.log")
	logger.Log.Info("日誌初始化完成")

	if !config.AppConfig.IsDevelopment() && !config.AppConfig.NotifyConfig.TelegramConfigured() {
		logger.Log.Warn("沒有設定 Telegram（TELEGRAM_BOT_TOKEN / TELEGRAM_CHAT_ID），任務失敗與安全事件都不會通知")
	}

	// 初始化資料庫
	db, err := database.InitializeDB()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}

	// 初始化排程器
	cronScheduler := scheduler.NewCronScheduler(db)

	// 初始化 AppServices
	services := app.NewAppServices(db, cronScheduler)

	// 允許目標清單要在排程器開始跑之前載入，不然啟動當下的任務全部會被擋
	if err := services.AllowedTargetService.Reload(); err != nil {
		log.Fatalf("載入允許目標清單失敗: %v", err)
	}

	// 初始化 Gin 引擎 & 註冊路由
	if !config.AppConfig.IsDevelopment() {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	// 只採用 TRUSTED_PROXIES 內代理送來的 X-Forwarded-For；空 = 一律用 TCP 連線 IP（gin 預設是全部信任，可被偽造）
	if err := r.SetTrustedProxies(config.AppConfig.TrustedProxies); err != nil {
		log.Fatalf("TRUSTED_PROXIES 無效: %v", err)
	}
	allowedIPs, proxies := "不限制", "無"
	if len(config.AppConfig.AllowedClientIPs) > 0 {
		allowedIPs = fmt.Sprint(config.AppConfig.AllowedClientIPs)
	}
	if len(config.AppConfig.TrustedProxies) > 0 {
		proxies = fmt.Sprint(config.AppConfig.TrustedProxies)
	}
	logger.Log.Infof("IP 白名單：%s；信任代理：%s", allowedIPs, proxies)
	r.Use(gin.LoggerWithConfig(gin.LoggerConfig{SkipPaths: []string{"/healthz"}}), gin.Recovery())
	r = router.SetupRouter(r, services, db)

	// 啟動排程器
	cronScheduler.StartScheduler()

	// 啟動 HTTP 服務，設定逾時避免慢速連線（Slowloris）長期占用
	port := config.AppConfig.ServerPort
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("服務啟動中，端口：%s", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("服務啟動失敗: %v", err)
		}
	}()

	// 等待信號以安全退出
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit
	log.Println("服務關閉中...")

	cronScheduler.StopCronScheduler()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("服務關閉失敗: %v", err)
	}
	log.Println("服務已關閉")
}
