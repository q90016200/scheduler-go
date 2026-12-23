package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

// systemd credential 要蓋過 .env／環境變數；沒有的檔案不影響；結尾換行去掉、其餘字元原樣保留
func TestReadSourcesCredentials(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	t.Setenv("POSTGRES_PASSWORD", "from-env")
	t.Setenv("APP_SECRET", "env-secret")
	if err := os.WriteFile(filepath.Join(dir, "POSTGRES_PASSWORD"), []byte("p '$x\\ \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	readSources("APP_SECRET", "POSTGRES_PASSWORD")

	if got := viper.GetString("POSTGRES_PASSWORD"); got != "p '$x\\ " {
		t.Errorf("POSTGRES_PASSWORD = %q", got)
	}
	if got := viper.GetString("APP_SECRET"); got != "env-secret" {
		t.Errorf("APP_SECRET = %q", got)
	}
}

// 每日比對沒另外設 bot／聊天室就共用主服務的（含安全 topic）；有設就用自己的，不帶主服務的 topic
func TestLoadAuditConfigTelegramFallback(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	t.Chdir(t.TempDir())
	for k, v := range map[string]string{
		"POSTGRES_HOST": "h", "POSTGRES_PORT": "1", "POSTGRES_DATABASE": "d",
		"AUDIT_POSTGRES_USER": "u", "AUDIT_POSTGRES_PASSWORD": "p",
		"TELEGRAM_BOT_TOKEN": "main", "TELEGRAM_CHAT_ID": "1", "TELEGRAM_SECURITY_TOPIC_ID": "7",
	} {
		t.Setenv(k, v)
	}
	c, err := LoadAuditConfig()
	if err != nil || c.BotToken != "main" || c.ChatID != "1" || c.TopicID != "7" {
		t.Errorf("共用: %+v, %v", c, err)
	}
	t.Setenv("AUDIT_TELEGRAM_BOT_TOKEN", "own")
	t.Setenv("AUDIT_TELEGRAM_CHAT_ID", "2")
	c, err = LoadAuditConfig()
	if err != nil || c.BotToken != "own" || c.ChatID != "2" || c.TopicID != "" {
		t.Errorf("分開: %+v, %v", c, err)
	}
}
