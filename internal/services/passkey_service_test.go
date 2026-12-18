package services

import (
	"errors"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

func TestPasskeyChallengeSingleUseAndExpiry(t *testing.T) {
	s, err := NewPasskeyService(nil, "localhost", []string{"http://localhost:8080"})
	if err != nil {
		t.Fatal(err)
	}
	live := webauthn.SessionData{Challenge: "a", Expires: time.Now().Add(time.Minute)}
	if err := s.remember(&live, "u1"); err != nil {
		t.Fatal(err)
	}
	if p, ok := s.take("a"); !ok || p.userID != "u1" {
		t.Fatal("第一次應該拿得到")
	}
	if _, ok := s.take("a"); ok {
		t.Fatal("挑戰只能用一次")
	}
	old := webauthn.SessionData{Challenge: "b", Expires: time.Now().Add(-time.Second)}
	_ = s.remember(&old, "")
	if _, ok := s.take("b"); ok {
		t.Fatal("過期的挑戰不能用")
	}
}

func TestPasskeyDisabled(t *testing.T) {
	s, err := NewPasskeyService(nil, "", nil)
	if err != nil || s.Enabled() {
		t.Fatal("沒設定時應該是關閉")
	}
	if _, err := s.BeginLogin(); !errors.Is(err, ErrPasskeyDisabled) {
		t.Fatalf("got %v", err)
	}
}
