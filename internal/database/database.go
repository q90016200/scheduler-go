package database

import (
	"fmt"
	"strings"
	"time"

	"github.com/q90016200/scheduler-go/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
	"log"
	"os"
)

// InitializeDB 初始化資料庫連接
func InitializeDB() (*gorm.DB, error) {
	return Open(config.AppConfig.PostgresConfig)
}

// dsnEscaper DSN 的值用單引號包起來時要跳脫的字元；不跳脫的話密碼有空白、引號或反斜線會連不上
var dsnEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

// Open 用指定的連線設定連接資料庫
func Open(pg config.PostgresConfig) (*gorm.DB, error) {
	// 資料庫連接字串
	dsn := fmt.Sprintf(
		"host=%s port=%s user=%s password='%s' dbname=%s sslmode=%s TimeZone=%s",
		pg.Host,
		pg.Port,
		pg.Username,
		dsnEscaper.Replace(pg.Password),
		pg.Database,
		pg.SSLMode,
		time.Local.String(),
	)

	log.Printf("Connecting to database %s:%s/%s", pg.Host, pg.Port, pg.Database)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		TranslateError: true,
		// ParameterizedQueries：錯誤與慢查詢日誌只印 ?，不印值（密碼雜湊、header token 會進 journal / docker logs）
		Logger: gormlogger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), gormlogger.Config{
			SlowThreshold: 200 * time.Millisecond, LogLevel: gormlogger.Warn, Colorful: true, ParameterizedQueries: true,
		}),
	})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(pg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(pg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(time.Duration(pg.ConnMaxLifetimeMinutes) * time.Minute)

	return db, nil
}
