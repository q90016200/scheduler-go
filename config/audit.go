package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

// AuditConfig 每日比對（cmd/audit）的設定：自己的唯讀 DB 帳號、自己的 bot 與聊天室
type AuditConfig struct {
	Postgres PostgresConfig
	BotToken string
	ChatID   string
}

// LoadAuditConfig 不走 LoadConfig：比對程式不該需要（也拿不到）服務的 APP_SECRET 與 DB 密碼。
// 就算有錯，能讀到的部分仍會回傳，讓呼叫端有機會把錯誤送到 Telegram
func LoadAuditConfig() (AuditConfig, error) {
	readSources("AUDIT_POSTGRES_PASSWORD", "AUDIT_TELEGRAM_BOT_TOKEN")
	setTimezone()

	c := AuditConfig{
		Postgres: PostgresConfig{
			Host:         viper.GetString("POSTGRES_HOST"),
			Port:         viper.GetString("POSTGRES_PORT"),
			Database:     viper.GetString("POSTGRES_DATABASE"),
			SSLMode:      viper.GetString("POSTGRES_SSLMODE"),
			Username:     viper.GetString("AUDIT_POSTGRES_USER"),
			Password:     viper.GetString("AUDIT_POSTGRES_PASSWORD"),
			MaxOpenConns: 1,
		},
		BotToken: viper.GetString("AUDIT_TELEGRAM_BOT_TOKEN"),
		ChatID:   viper.GetString("AUDIT_TELEGRAM_CHAT_ID"),
	}
	var missing []string
	for _, r := range []struct{ key, val string }{
		{"POSTGRES_HOST", c.Postgres.Host},
		{"POSTGRES_PORT", c.Postgres.Port},
		{"POSTGRES_DATABASE", c.Postgres.Database},
		{"AUDIT_POSTGRES_USER", c.Postgres.Username},
		{"AUDIT_POSTGRES_PASSWORD", c.Postgres.Password},
		{"AUDIT_TELEGRAM_BOT_TOKEN", c.BotToken},
		{"AUDIT_TELEGRAM_CHAT_ID", c.ChatID},
	} {
		if r.val == "" {
			missing = append(missing, r.key)
		}
	}
	if len(missing) > 0 {
		return c, fmt.Errorf("缺少設定: %s", strings.Join(missing, ", "))
	}
	if c.ChatID == viper.GetString("TELEGRAM_CHAT_ID") {
		return c, errors.New("AUDIT_TELEGRAM_CHAT_ID 要和 TELEGRAM_CHAT_ID 不同（比對結果要送到另一個聊天室）")
	}
	return c, nil
}
