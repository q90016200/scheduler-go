package scheduler

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestToJSONColumn(t *testing.T) {
	cases := []struct {
		name, in string
		asIs     bool // true = 原樣存；false = 包成 {"raw": ...}
	}{
		{"json", `{"a":1}`, true},
		{"emoji surrogate pair", `"\ud83d\ude00"`, true},
		{"大寫 hex 的 pair", `"\uD83D\uDE00"`, true},
		{"跳脫的反斜線", `"\\u0000 \\ud800"`, true},
		{"一般 escape", `"\u0041\n\""`, true},
		{"純文字", "hello", false},
		{"超大指數", `{"a":1e1000000}`, false},
		{"NUL byte", "a\x00b", false},
		{"u0000 escape", `{"a":"\u0000"}`, false},
		{"u0000 key", `{"\u0000":1}`, false},
		{"反斜線後的真 u0000", `"\\\u0000"`, false},
		{"單獨高位", `"\ud800"`, false},
		{"單獨低位", `"\udc00"`, false},
		{"兩個高位", `"\ud800\ud800"`, false},
		{"高位接一般字元", `"\ud800abcdef"`, false},
		{"順序顛倒", `"\udc00\ud800"`, false},
		{"JSON 內非法 UTF-8", "\"\xff\"", false},
		{"截斷切在多位元組中間", strings.Repeat("a", maxLogOutputLen-1) + "中", false},
		{"截斷後不再是 JSON", `"` + strings.Repeat("a", maxLogOutputLen) + `"`, false},
	}
	for _, c := range cases {
		got := toJSONColumn(c.in)
		if !json.Valid([]byte(got)) || !utf8.ValidString(got) || !jsonbSafe(got) {
			t.Errorf("%s: jsonb 收不下: %q", c.name, got)
		}
		if asIs := got == c.in; asIs != c.asIs {
			t.Errorf("%s: asIs=%v want %v (%q)", c.name, asIs, c.asIs, got)
		}
		if !c.asIs {
			var m map[string]string
			if err := json.Unmarshal([]byte(got), &m); err != nil || m["raw"] == "" || len(m["raw"]) > maxLogOutputLen+2 {
				t.Errorf("%s: 包裝結果不對: %v %q", c.name, err, got)
			}
		}
	}
	if got := toJSONColumn(""); got != "{}" {
		t.Errorf("空字串: %q", got)
	}
}

func TestToTextColumn(t *testing.T) {
	if got, want := toTextColumn("a\x00b\xffc中"), "a\uFFFDb\uFFFDc中"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
