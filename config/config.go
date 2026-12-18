package config

import (
	"log"
	"net/netip"
	"strings"
	"time"
	_ "time/tzdata" // 內嵌時區資料庫，容器映像沒裝 tzdata 時 LoadLocation 仍可用

	"github.com/spf13/viper"
)

// Config 定義應用程式配置
type Config struct {
	AppEnv                    string
	ServerPort                string
	AppSecret                 string
	PostgresConfig            PostgresConfig
	SessionMaxAgeSeconds      int
	CookieSecure              bool
	AllowedClientIPs          []netip.Prefix // 空 = 不限制來源 IP
	WebAuthnRPID              string         // passkey 綁定的網域（如 scheduler.example.com）；空 = 不提供 passkey
	WebAuthnOrigins           []string       // 瀏覽器網址列的來源（含 https:// 與埠號）
	TrustedProxies            []string       // 空 = 不信任任何代理的 X-Forwarded-For
	ExecutionLogRetentionDays int
	LogLevel                  string
	NotifyConfig              NotifyConfig
}

// NotifyConfig 失敗通知的兩個管道設定；任一管道必要欄位為空就視為未啟用
type NotifyConfig struct {
	TelegramBotToken string
	TelegramChatID   string
	SlackWebhookURL  string
}

// TelegramConfigured 必要欄位皆有值才視為啟用
func (n NotifyConfig) TelegramConfigured() bool {
	return n.TelegramBotToken != "" && n.TelegramChatID != ""
}

// SlackConfigured webhook 有值才視為啟用
func (n NotifyConfig) SlackConfigured() bool {
	return n.SlackWebhookURL != ""
}

// PostgresConfig PostgreSQL 配置
type PostgresConfig struct {
	Username               string
	Password               string
	Host                   string
	Port                   string
	Database               string
	SSLMode                string
	MaxOpenConns           int
	MaxIdleConns           int
	ConnMaxLifetimeMinutes int
}

// AppConfig 全域配置變數
var AppConfig Config

// IsDevelopment 是否為開發環境
func (c Config) IsDevelopment() bool {
	return c.AppEnv == "development"
}

// LoadConfig 載入配置
func LoadConfig() {
	viper.SetConfigFile(".env")
	viper.AutomaticEnv() // 支援環境變數

	if err := viper.ReadInConfig(); err != nil {
		log.Printf("沒有找到 .env 配置文件，將使用環境變數: %v", err)
	}

	viper.SetDefault("APP_ENV", "development")
	viper.SetDefault("SESSION_MAX_AGE", 604800)
	viper.SetDefault("COOKIE_SECURE", true)
	viper.SetDefault("EXECUTION_LOG_RETENTION_DAYS", 120)
	viper.SetDefault("TIMEZONE", "Asia/Taipei")
	viper.SetDefault("POSTGRES_SSLMODE", "disable")
	viper.SetDefault("POSTGRES_MAX_OPEN_CONNS", 25)
	viper.SetDefault("POSTGRES_MAX_IDLE_CONNS", 5)
	viper.SetDefault("POSTGRES_CONN_MAX_LIFETIME_MINUTES", 60)

	sessionMaxAge := viper.GetInt("SESSION_MAX_AGE")
	if sessionMaxAge <= 0 {
		sessionMaxAge = 604800
	}

	allowedClientIPs, err := ParsePrefixes(viper.GetString("ALLOWED_CLIENT_IPS"))
	if err != nil {
		log.Fatalf("ALLOWED_CLIENT_IPS 格式錯誤: %v", err)
	}
	trustedProxies, err := ParsePrefixes(viper.GetString("TRUSTED_PROXIES"))
	if err != nil {
		log.Fatalf("TRUSTED_PROXIES 格式錯誤: %v", err)
	}
	var trustedProxyStrs []string
	for _, p := range trustedProxies {
		trustedProxyStrs = append(trustedProxyStrs, p.String())
	}

	// passkey：兩個要一起設（RP ID 是網域、origins 是完整網址），只設一個多半是設錯，直接停下來
	webAuthnRPID := strings.TrimSpace(viper.GetString("WEBAUTHN_RP_ID"))
	var webAuthnOrigins []string
	for o := range strings.SplitSeq(viper.GetString("WEBAUTHN_ORIGINS"), ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			webAuthnOrigins = append(webAuthnOrigins, o)
		}
	}
	if (webAuthnRPID == "") != (len(webAuthnOrigins) == 0) {
		log.Fatalf("WEBAUTHN_RP_ID 與 WEBAUTHN_ORIGINS 要一起設定（或都留空關閉 passkey）")
	}

	executionLogRetentionDays := viper.GetInt("EXECUTION_LOG_RETENTION_DAYS")
	if executionLogRetentionDays <= 0 {
		executionLogRetentionDays = 120
	}

	location, err := time.LoadLocation(viper.GetString("TIMEZONE"))
	if err != nil {
		log.Fatalf("TIMEZONE 無效: %v", err)
	}
	// TIMEZONE 直接設成 time.Local：cron 排程（robfig/cron 預設用 time.Local）、DB 連線 TimeZone、日誌時間戳共用，
	// 不受主機/容器本機時區影響
	time.Local = location

	AppConfig = Config{
		AppEnv:                    viper.GetString("APP_ENV"),
		ServerPort:                viper.GetString("SERVER_PORT"),
		AppSecret:                 viper.GetString("APP_SECRET"),
		SessionMaxAgeSeconds:      sessionMaxAge,
		CookieSecure:              viper.GetBool("COOKIE_SECURE"),
		AllowedClientIPs:          allowedClientIPs,
		WebAuthnRPID:              webAuthnRPID,
		WebAuthnOrigins:           webAuthnOrigins,
		TrustedProxies:            trustedProxyStrs,
		ExecutionLogRetentionDays: executionLogRetentionDays,
		LogLevel:                  viper.GetString("LOG_LEVEL"),
		NotifyConfig: NotifyConfig{
			TelegramBotToken: viper.GetString("TELEGRAM_BOT_TOKEN"),
			TelegramChatID:   viper.GetString("TELEGRAM_CHAT_ID"),
			SlackWebhookURL:  viper.GetString("SLACK_WEBHOOK_URL"),
		},
		PostgresConfig: PostgresConfig{
			Username:               viper.GetString("POSTGRES_USER"),
			Password:               viper.GetString("POSTGRES_PASSWORD"),
			Host:                   viper.GetString("POSTGRES_HOST"),
			Port:                   viper.GetString("POSTGRES_PORT"),
			Database:               viper.GetString("POSTGRES_DATABASE"),
			SSLMode:                viper.GetString("POSTGRES_SSLMODE"),
			MaxOpenConns:           viper.GetInt("POSTGRES_MAX_OPEN_CONNS"),
			MaxIdleConns:           viper.GetInt("POSTGRES_MAX_IDLE_CONNS"),
			ConnMaxLifetimeMinutes: viper.GetInt("POSTGRES_CONN_MAX_LIFETIME_MINUTES"),
		},
	}

	required := []struct{ key, val string }{
		{"SERVER_PORT", AppConfig.ServerPort},
		{"APP_SECRET", AppConfig.AppSecret},
		{"POSTGRES_HOST", AppConfig.PostgresConfig.Host},
		{"POSTGRES_PORT", AppConfig.PostgresConfig.Port},
		{"POSTGRES_USER", AppConfig.PostgresConfig.Username},
		{"POSTGRES_PASSWORD", AppConfig.PostgresConfig.Password},
		{"POSTGRES_DATABASE", AppConfig.PostgresConfig.Database},
	}
	var missing []string
	for _, r := range required {
		if r.val == "" {
			missing = append(missing, r.key)
		}
	}
	if len(missing) > 0 {
		log.Fatalf("缺少必要的環境變數: %s", strings.Join(missing, ", "))
	}
	// APP_SECRET 用來推導 2FA secret 的加密金鑰，太短等於沒加密
	if len(AppConfig.AppSecret) < 32 {
		log.Fatalf("APP_SECRET 至少要 32 個字元（可用 openssl rand -base64 32 產生）")
	}
}

// ParsePrefixes 解析逗號分隔的 IP / CIDR 清單（單一 IP 視為 /32 或 /128），空字串回傳 nil。
// 任何一項格式錯誤都回傳錯誤，讓啟動直接失敗，避免「以為有擋其實沒擋」
func ParsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, err
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil {
			return nil, err
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}
