package models

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestTaskJSONMasksHeaders(t *testing.T) {
	out, err := json.Marshal(Task{ID: "x", Headers: `{"Authorization":"Bearer secret"}`})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "secret") || !strings.Contains(string(out), `Authorization`) {
		t.Fatalf("headers 沒有遮好：%s", out)
	}
	// 經由指標、巢狀（執行紀錄 Preload 的 Task）一樣要遮
	nested, _ := json.Marshal(struct{ Task *Task }{&Task{Headers: `{"k":"secret"}`}})
	if strings.Contains(string(nested), "secret") {
		t.Fatalf("巢狀沒有遮：%s", nested)
	}
	if MaskHeaders("not json") != "{}" {
		t.Fatal("壞掉的 JSON 應該回 {}")
	}
}

func TestRestoreHeaders(t *testing.T) {
	old := `{"Authorization":"Bearer secret","X-A":"1"}`
	got, err := RestoreHeaders(`{"Authorization":"******","X-B":"2"}`, old)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	_ = json.Unmarshal([]byte(got), &m)
	if m["Authorization"] != "Bearer secret" || m["X-B"] != "2" || len(m) != 2 {
		t.Fatalf("沿用舊值錯誤：%v", m) // X-A 被使用者刪掉了，不能留著
	}
	if _, err := RestoreHeaders(`{"New":"******"}`, old); !errors.Is(err, ErrMaskedHeader) {
		t.Fatalf("沒有舊值應該回錯：%v", err)
	}
	if _, err := RestoreHeaders(`{"A":"******"}`, ""); !errors.Is(err, ErrMaskedHeader) {
		t.Fatalf("新建任務不能用遮罩值：%v", err)
	}
}
