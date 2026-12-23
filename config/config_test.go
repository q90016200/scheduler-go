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
