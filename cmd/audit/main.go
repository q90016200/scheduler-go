// audit 每日比對：把會影響「誰能登入、任務打去哪」的 6 張表跟上次的快照比，結果送到獨立的 Telegram 聊天室。
// 由 root 的 systemd timer 執行（deploy/schedule-go-audit.*），跑完就結束；沒變也會發，沒收到訊息就是有問題。
// 刻意跟服務分開：服務被駭也關不掉它、碰不到快照、拿不到它的 bot token
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/database"
	"github.com/q90016200/scheduler-go/internal/notify"
)

const timeFmt = "2006-01-02 15:04:05"

func main() {
	log.SetFlags(0) // journal 自己有時間
	cfg, err := config.LoadAuditConfig()
	if err == nil {
		err = run(cfg)
	}
	if err == nil {
		return
	}
	// 比對本身失敗也要讓人知道；連這則都送不出去時，就靠「今天沒收到訊息」發現
	if cfg.BotToken != "" && cfg.ChatID != "" {
		if sendErr := send(cfg, "⚠️ 每日比對失敗，今天沒有比對\n錯誤："+err.Error()); sendErr != nil {
			log.Printf("失敗通知也送不出去: %v", sendErr)
		}
	}
	log.Fatalf("比對失敗: %v", err)
}

func run(cfg config.AuditConfig) error {
	path := filepath.Join(stateDir(), "snapshot.json")
	old, err := load(path)
	if err != nil {
		return fmt.Errorf("讀取舊快照失敗（檔案可能壞了或被改過）: %w", err)
	}
	db, err := database.Open(cfg.Postgres)
	if err != nil {
		return fmt.Errorf("連線資料庫失敗: %w", err)
	}
	now, err := takeSnapshot(db)
	if err != nil {
		return err
	}

	text, details := report(old, now)
	for _, line := range details { // Telegram 有長度上限，完整清單留在 journal
		log.Println(line)
	}
	// 先送出、再換快照：送失敗時留著舊快照，下次還比得出這些變動
	if err := send(cfg, text); err != nil {
		return err
	}
	if err := save(path, now); err != nil {
		return fmt.Errorf("寫入快照失敗: %w", err)
	}
	log.Printf("比對完成，%d 筆變動", len(details))
	return nil
}

func send(cfg config.AuditConfig, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return notify.SendTo(ctx, cfg.BotToken, cfg.ChatID, "", text+"\n時間："+time.Now().Format(timeFmt))
}

// stateDir systemd 的 StateDirectory=（/var/lib/schedule-go-audit）
func stateDir() string {
	if d := os.Getenv("STATE_DIRECTORY"); d != "" {
		return d
	}
	return "/var/lib/schedule-go-audit"
}

// load 沒有舊快照（第一次跑）回 nil
func load(path string) (*snapshot, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Tables == nil {
		return nil, errors.New("內容不完整")
	}
	return &s, nil
}

// save 先寫暫存檔再改名，寫到一半斷電也不會留下壞掉的快照
func save(path string, s *snapshot) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
