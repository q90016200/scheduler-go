// Package ssrf 控制排程任務能連到哪裡。規則：
//
//  1. 雲端 metadata、link-local、未指定位址：永遠擋，寫進清單也沒用
//  2. 其他目標必須在管理員維護的「允許目標」清單上：網域格式（api.foo.com、*.foo.com）比對 URL 上的主機名稱，
//     IP 格式（10.0.5.0/24、10.0.5.3）比對實際連到的 IP
//  3. 本機（loopback）只有清單用 IP 明寫才放行；網域名稱解析到本機一律擋
//
// 檢查在 syscall connect 前、對已解析出的實際 IP 進行（net.Dialer.Control），所以不會被 DNS rebinding 繞過；
// HTTP 每一次轉址都會重新撥號，同樣會被檢查。清單為空 = 什麼都不能連。
package ssrf

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// ErrNotAllowed 目標不在允許清單上（或是永遠禁止的位址）
var ErrNotAllowed = errors.New("目標不在允許清單上")

// 永遠禁止的特定位址：AWS IPv6 metadata、阿里雲 metadata（169.254.0.0/16 已在 link-local 裡）
var alwaysBlockedAddrs = []netip.Addr{
	netip.MustParseAddr("fd00:ec2::254"),
	netip.MustParseAddr("100.100.100.200"),
}

// Policy 解析好的允許清單；用 atomic 指標整份替換，讀取不用鎖
type Policy struct {
	hosts    []string // 小寫；"*.foo.com" 存成 ".foo.com"
	prefixes []netip.Prefix
}

var current atomic.Pointer[Policy]

// generation 每次換清單就 +1；沿用中的連線（gRPC 快取）靠它知道要重連，重連才會再檢查一次
var generation atomic.Uint64

// Generation 目前清單的版本號
func Generation() uint64 { return generation.Load() }

func init() { current.Store(&Policy{}) }

// SetAllowlist 用新的清單取代目前的規則；任何一項格式錯誤就整份不套用
func SetAllowlist(patterns []string) error {
	p := &Policy{}
	for _, raw := range patterns {
		norm, err := NormalizePattern(raw)
		if err != nil {
			return fmt.Errorf("%q: %w", raw, err)
		}
		if pfx, ok := parsePrefix(norm); ok {
			p.prefixes = append(p.prefixes, pfx)
		} else {
			p.hosts = append(p.hosts, strings.TrimPrefix(norm, "*"))
		}
	}
	current.Store(p)
	generation.Add(1)
	return nil
}

// NormalizePattern 驗證並正規化一筆清單項目：IP、CIDR、主機名稱、或 *.主機名稱
func NormalizePattern(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if s == "" {
		return "", errors.New("不能是空的")
	}
	if pfx, ok := parsePrefix(s); ok {
		return pfx.String(), nil
	}
	if strings.Contains(s, "/") {
		ip, bits, _ := strings.Cut(s, "/")
		if _, err := netip.ParseAddr(ip); err == nil {
			return "", fmt.Errorf("CIDR 格式錯誤：/%s 不是合法的網段長度", bits)
		}
		// 最常見的錯誤是貼整個網址，直接告訴使用者該填什麼
		_, rest, found := strings.Cut(s, "://")
		if !found {
			rest = s
		}
		if u, err := url.Parse("//" + rest); err == nil && u.Hostname() != "" {
			return "", fmt.Errorf("不用貼整個網址，填主機就好：%s", u.Hostname())
		}
	}
	host := strings.TrimPrefix(s, "*.")
	if !validHostname(host) || strings.Contains(host, "*") {
		return "", errors.New("只能是 IP、CIDR（10.0.0.0/8）、網域（api.foo.com）或 *.網域；不要加 http:// 或埠號")
	}
	return s, nil
}

func parsePrefix(s string) (netip.Prefix, bool) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, false
		}
		return p.Masked(), true
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, false
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), true
}

func validHostname(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for label := range strings.SplitSeq(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func (p *Policy) hostAllowed(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, h := range p.hosts {
		if h == host || (strings.HasPrefix(h, ".") && strings.HasSuffix(host, h)) {
			return true
		}
	}
	return false
}

func (p *Policy) ipAllowed(ip netip.Addr) bool {
	for _, pfx := range p.prefixes {
		if pfx.Contains(ip) {
			return true
		}
	}
	return false
}

func alwaysBlocked(ip netip.Addr) bool {
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() ||
		slices.Contains(alwaysBlockedAddrs, ip)
}

// check host 是 URL / endpoint 上的主機名稱（或 IP），ip 是實際要連的位址
func (p *Policy) check(host string, ip netip.Addr) error {
	ip = ip.Unmap()
	if alwaysBlocked(ip) {
		return fmt.Errorf("%w：%s 是禁止連線的位址", ErrNotAllowed, ip)
	}
	ipOK := p.ipAllowed(ip)
	if ip.IsLoopback() && !ipOK {
		return fmt.Errorf("%w：本機位址 %s 必須在清單上用 IP 明寫", ErrNotAllowed, ip)
	}
	if ipOK || p.hostAllowed(host) {
		return nil
	}
	return fmt.Errorf("%w：%s（%s）", ErrNotAllowed, host, ip)
}

// DialContext 給 HTTP transport 用：addr 是 URL 上的「主機:埠」（還沒解析），所以主機名稱與實際 IP 都看得到
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	return dial(ctx, network, addr, host)
}

// DialerFor 給 gRPC 用：gRPC 自己解析 DNS，撥號時拿到的已經是 IP，所以要先把 endpoint 上的主機名稱記下來
func DialerFor(host string) func(ctx context.Context, addr string) (net.Conn, error) {
	return func(ctx context.Context, addr string) (net.Conn, error) {
		return dial(ctx, "tcp", addr, host)
	}
}

func dial(ctx context.Context, network, addr, host string) (net.Conn, error) {
	policy := current.Load()
	d := &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		return policy.check(host, ap.Addr())
	}}
	return d.DialContext(ctx, network, addr)
}

// TargetHost 取出任務 endpoint 的主機名稱：http 任務是 URL（只接受 http/https），rpc 任務是 gRPC target（host:port，可帶 dns:///）
func TargetHost(taskType, endpoint string) (string, error) {
	if taskType == "http" {
		u, err := url.Parse(endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return "", errors.New("endpoint 必須是 http:// 或 https:// 開頭的網址")
		}
		return u.Hostname(), nil
	}
	target := strings.TrimPrefix(endpoint, "dns:///")
	if strings.Contains(target, "://") || strings.HasPrefix(target, "unix:") {
		return "", errors.New("rpc endpoint 格式須為 host:port")
	}
	// gRPC 會把 target 當 URL 解析（? # 之後丟掉、%XX 解碼），所以只收嚴格的 host:port，
	// 否則這裡看到的主機名稱和實際連線的不是同一個
	host, port, err := net.SplitHostPort(target)
	if err != nil || !validRPCHost(host) {
		return "", errors.New("rpc endpoint 格式須為 host:port")
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return "", errors.New("rpc endpoint 格式須為 host:port")
	}
	return host, nil
}

// validRPCHost 只收 IP（不含 zone）或主機名稱；底線是為了 docker 服務名
func validRPCHost(h string) bool {
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.Zone() == ""
	}
	return validHostname(strings.ReplaceAll(strings.ToLower(strings.TrimSuffix(h, ".")), "_", "a"))
}

// CheckTarget 建立/修改任務時先檢查一次，讓使用者馬上看到看得懂的錯誤（真正的關卡在撥號時）。
// 主機名稱只被 IP 規則涵蓋時，要查一次 DNS 才知道
func CheckTarget(ctx context.Context, host string) error {
	policy := current.Load()
	if ip, err := netip.ParseAddr(host); err == nil {
		return policy.check(host, ip)
	}
	if policy.hostAllowed(host) {
		return nil
	}
	if len(policy.prefixes) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err == nil {
			for _, ip := range ips {
				if policy.check(host, ip) == nil {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("%w：%s", ErrNotAllowed, host)
}

// LikelyAllowed 列表顯示用的快速判斷（不查 DNS）：只有「確定不在清單上」才回 false
func LikelyAllowed(host string) bool {
	policy := current.Load()
	if ip, err := netip.ParseAddr(host); err == nil {
		return policy.check(host, ip) == nil
	}
	return policy.hostAllowed(host) || len(policy.prefixes) > 0
}

// PatternMatches 這條清單項目（已正規化）是否涵蓋這個 host，不查 DNS：
// 主機名稱規則比對 host，IP/CIDR 規則只比對字面 IP 的 host。給「這條規則被幾個任務用到」的統計用
func PatternMatches(pattern, host string) bool {
	if pfx, ok := parsePrefix(pattern); ok {
		ip, err := netip.ParseAddr(host)
		return err == nil && pfx.Contains(ip.Unmap())
	}
	p := &Policy{hosts: []string{strings.TrimPrefix(pattern, "*")}}
	return p.hostAllowed(host)
}
