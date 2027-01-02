package ssrf

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func mustSet(t *testing.T, patterns ...string) {
	t.Helper()
	if err := SetAllowlist(patterns); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetAllowlist(nil) })
}

func TestPolicyCheck(t *testing.T) {
	mustSet(t, "api.example.com", "*.internal.example", "10.0.5.0/24", "127.0.0.1")
	p := current.Load()

	cases := []struct {
		host, ip string
		ok       bool
	}{
		{"api.example.com", "93.184.216.34", true},           // 網域完全符合
		{"API.Example.com.", "93.184.216.34", true},          // 大小寫、結尾的點不影響
		{"x.api.example.com", "93.184.216.34", false},        // 沒寫 *. 就不含子網域
		{"a.b.internal.example", "10.9.9.9", true},           // *. 含多層子網域
		{"internal.example", "10.9.9.9", false},              // *.foo 不含 foo 本身
		{"whatever.test", "10.0.5.7", true},                  // IP 規則比對實際 IP
		{"whatever.test", "10.0.6.7", false},                 // 不在清單
		{"127.0.0.1", "127.0.0.1", true},                     // 本機用 IP 明寫了
		{"api.example.com", "127.0.0.2", false},              // 網域對了但解析到本機（沒明寫的 IP）→ 擋
		{"api.example.com", "169.254.169.254", false},        // metadata 永遠擋
		{"api.example.com", "100.100.100.200", false},        // 阿里雲 metadata
		{"api.example.com", "fd00:ec2::254", false},          // AWS IPv6 metadata
		{"api.example.com", "0.0.0.0", false},                // 未指定位址
		{"api.example.com", "::ffff:169.254.169.254", false}, // IPv4-mapped 也擋
	}
	for _, c := range cases {
		err := p.check(c.host, netip.MustParseAddr(c.ip))
		if (err == nil) != c.ok {
			t.Errorf("check(%s, %s) = %v, want ok=%v", c.host, c.ip, err, c.ok)
		}
	}
}

func TestNormalizePattern(t *testing.T) {
	good := map[string]string{
		" API.Example.com. ": "api.example.com",
		"*.Foo.com":          "*.foo.com",
		"10.0.5.9/24":        "10.0.5.0/24",
		"10.0.5.9":           "10.0.5.9/32",
		"::1":                "::1/128",
	}
	for in, want := range good {
		got, err := NormalizePattern(in)
		if err != nil || got != want {
			t.Errorf("NormalizePattern(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "*", "http://foo.com", "foo.com:80", "foo.*.com", "10.0.0.0/99", "-bad.com", "a b.com"} {
		if _, err := NormalizePattern(bad); err == nil {
			t.Errorf("NormalizePattern(%q) 應該失敗", bad)
		}
	}
}

// 貼整個網址時要直接說該填什麼
func TestNormalizePatternHint(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.foo.com/v1?x=1": "填主機就好：api.foo.com", "http://10.0.0.1:8080": "填主機就好：10.0.0.1",
		"api.foo.com:80/path": "填主機就好：api.foo.com", "10.0.0.0/99": "CIDR 格式錯誤", "foo.com:80": "不要加 http:// 或埠號",
	} {
		if _, err := NormalizePattern(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s：%v，要包含 %q", in, err, want)
		}
	}
}

func TestTargetHost(t *testing.T) {
	good := []struct{ typ, endpoint, host string }{
		{"http", "https://api.example.com/path?x=1", "api.example.com"},
		{"http", "http://10.0.0.1:8080/", "10.0.0.1"},
		{"rpc", "grpc.internal:50051", "grpc.internal"},
		{"rpc", "dns:///grpc.internal:50051", "grpc.internal"},
		{"rpc", "my_svc:50051", "my_svc"},
		{"rpc", "[fd00::1]:50051", "fd00::1"},
	}
	for _, c := range good {
		if h, err := TargetHost(c.typ, c.endpoint); err != nil || h != c.host {
			t.Errorf("TargetHost(%s, %s) = %q, %v", c.typ, c.endpoint, h, err)
		}
	}
	for _, c := range [][2]string{{"http", "ftp://x.com"}, {"http", "x.com"}, {"rpc", "unix:///tmp/sock"}, {"rpc", "passthrough:///x:1"}, {"rpc", "nohost"},
		// gRPC 把 target 當 URL 解析，這些會讓檢查到的主機和實際連線的不同
		{"rpc", "attacker.com?.foo.com:1"}, {"rpc", "attacker.com#.foo.com:1"}, {"rpc", "10.0.0.5%3a50051?.foo.com:1"},
		{"rpc", "attacker.com/.foo.com:1"}, {"rpc", "[fe80::1%25eth0]:1"}, {"rpc", ":50051"}, {"rpc", "x.com:0"}, {"rpc", "x.com:http"},
	} {
		if _, err := TargetHost(c[0], c[1]); err == nil {
			t.Errorf("TargetHost(%s, %s) 應該失敗", c[0], c[1])
		}
	}
}

// 真的撥號：清單上的本機 IP 可以連，不在清單上的擋在 connect 之前
func TestDialContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	mustSet(t)
	if _, err := DialContext(context.Background(), "tcp", addr); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("不在清單上應該被擋：%v", err)
	}

	mustSet(t, "127.0.0.1")
	conn, err := DialContext(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatalf("清單上的 IP 應該可以連：%v", err)
	}
	conn.Close()

	// gRPC 路徑：撥號拿到的是 IP，但規則看 endpoint 上的主機名稱
	mustSet(t, "grpc.example")
	if _, err := DialerFor("grpc.example")(context.Background(), addr); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("網域對但解析到本機應該被擋：%v", err)
	}
}

func TestCheckTargetIPLiteral(t *testing.T) {
	mustSet(t, "10.0.0.0/8")
	if err := CheckTarget(context.Background(), "10.1.2.3"); err != nil {
		t.Fatal(err)
	}
	if err := CheckTarget(context.Background(), "192.168.1.1"); err == nil {
		t.Fatal("應該被擋")
	}
	if !LikelyAllowed("some.host") { // 有 IP 規則時，不查 DNS 就無法確定，列表上不標記
		t.Fatal("LikelyAllowed 應該是 true")
	}
	mustSet(t, "api.example.com")
	if LikelyAllowed("other.example.com") {
		t.Fatal("確定不在清單上應該是 false")
	}
}

func TestPatternMatches(t *testing.T) {
	cases := []struct {
		pattern, host string
		want          bool
	}{
		{"api.foo.com", "api.foo.com", true},
		{"api.foo.com", "API.foo.com.", true},
		{"api.foo.com", "x.api.foo.com", false},
		{"*.foo.com", "a.foo.com", true},
		{"*.foo.com", "a.b.foo.com", true},
		{"*.foo.com", "foo.com", false}, // 只涵蓋子網域
		{"*.foo.com", "evilfoo.com", false},
		{"10.0.5.0/24", "10.0.5.7", true},
		{"10.0.5.0/24", "10.0.6.7", false},
		{"10.0.5.0/24", "api.foo.com", false}, // IP 規則不做 DNS
		{"127.0.0.1/32", "127.0.0.1", true},
		{"::1/128", "::1", true},
		{"api.foo.com", "10.0.5.7", false},
	}
	for _, c := range cases {
		if got := PatternMatches(c.pattern, c.host); got != c.want {
			t.Errorf("PatternMatches(%q, %q) = %v, want %v", c.pattern, c.host, got, c.want)
		}
	}
}
