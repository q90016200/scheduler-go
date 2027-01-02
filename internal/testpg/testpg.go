// Package testpg 給需要真的 PostgreSQL 的測試用
package testpg

import (
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"testing"
)

// DSN 開一個用完就丟的 PostgreSQL，回傳 DSN；這台機器沒裝就跳過
func DSN(t *testing.T) string {
	t.Helper()
	for _, bin := range []string{"initdb", "pg_ctl", "postgres"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("PATH 裡沒有 %s", bin)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	dir := filepath.Join(t.TempDir(), "pg")
	if out, err := exec.Command("initdb", "-D", dir, "-U", "postgres", "-A", "trust", "--locale=C", "-E", "UTF8").CombinedOutput(); err != nil {
		t.Fatalf("initdb: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("pg_ctl", "-D", dir, "-m", "immediate", "-w", "stop").Run() })
	opts := fmt.Sprintf("-p %d -c listen_addresses=127.0.0.1 -c unix_socket_directories=''", port)
	if err := exec.Command("pg_ctl", "-D", dir, "-w", "-l", dir+".log", "-o", opts, "start").Run(); err != nil {
		t.Fatalf("pg_ctl start: %v", err)
	}
	return fmt.Sprintf("host=127.0.0.1 port=%d user=postgres dbname=postgres sslmode=disable", port)
}
