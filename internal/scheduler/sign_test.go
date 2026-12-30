package scheduler

import (
	"testing"
	"time"

	"github.com/q90016200/scheduler-go/internal/models"
)

func TestSignHeaders(t *testing.T) {
	task := &models.Task{Endpoint: "http://a.com/p?x=1", Method: "POST", Payload: `{"a":1}`}
	cfg := &models.SignConfig{Secret: "key", Template: "{{method}}{{path}}{{timestamp}}{{body}}", Headers: `{"X-Ts":"{{timestamp}}","x-sig":"v1={{signature}}"}`}
	all, secret, err := signHeaders(cfg, task, map[string]string{"X-Sig": "old", "A": "b"}, time.Unix(1000, 0))
	if err != nil {
		t.Fatal(err)
	}
	// printf 'POST/p?x=11000{"a":1}' | openssl dgst -sha256 -hmac key
	const want = "v1=f5b424886469c3a047c46a279f63fbd6938846a9376258bef6be74edde418518"
	if all["x-sig"] != want || all["X-Ts"] != "1000" || all["A"] != "b" || len(all) != 3 || secret["x-sig"] != want {
		t.Fatalf("all=%v secret=%v", all, secret)
	}
}
