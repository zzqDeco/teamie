// Package netguard provides pure-stdlib SSRF protection helpers: public IP/CIDR
// classification, internal hostname detection, DNS-pinned dialing, and redirect denial.
package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

var (
	// ErrInvalidAddress is returned when a dial target address cannot be split into host and port.
	ErrInvalidAddress = errors.New("invalid target address")
	// ErrResolveFailed is returned when host DNS resolution fails or returns no addresses.
	ErrResolveFailed = errors.New("target resolution failed")
	// ErrNonPublicTarget is returned when a target hostname or resolved IP is private, loopback, or reserved.
	ErrNonPublicTarget = errors.New("target address denied")
	// ErrDialFailed is returned when dialing all validated public addresses fails.
	ErrDialFailed = errors.New("target connection failed")
)

var deniedPrefixes = parseDeniedPrefixes([]string{
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
	"::/96",
	"::ffff:0:0/96",
	"64:ff9b::/96",
	"64:ff9b:1::/48",
	"100::/64",
	"2001::/23",
	"2001:db8::/32",
	"2002::/16",
	"fc00::/7",
	"fe80::/10",
	"ff00::/8",
})

var internalHostNames = map[string]struct{}{
	"localhost": {}, "postgres": {}, "redis": {}, "chat": {}, "identity": {},
	"realtime": {}, "marketplace": {}, "push": {}, "agent-control": {},
	"agent-runtime": {}, "llm-gateway": {}, "sandbox": {}, "caddy": {}, "web": {},
}

func parseDeniedPrefixes(raw []string) []netip.Prefix {
	out := make([]netip.Prefix, len(raw))
	for i, s := range raw {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// IsPublicAddr reports whether ip is a valid globally routable unicast address
// outside all RFC 6890 / IANA private, loopback, link-local, carrier-grade NAT,
// documentation, and special-use ranges.
func IsPublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() {
		return false
	}
	for _, p := range deniedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// IsPublicIP reports whether ip is a globally routable public unicast address.
func IsPublicIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return IsPublicAddr(addr)
}

// IsInternalHostname reports whether host names an internal Teamie service,
// localhost, single-label canary alias, or private local DNS suffix.
// Multi-label public hosts such as "app-canary.example.com" are permitted.
func IsInternalHostname(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" {
		return true
	}
	if _, internal := internalHostNames[h]; internal {
		return true
	}
	if !strings.Contains(h, ".") && strings.HasSuffix(h, "-canary") {
		return true
	}
	return strings.HasSuffix(h, ".localhost") ||
		strings.HasSuffix(h, ".local") ||
		strings.HasSuffix(h, ".internal") ||
		strings.HasSuffix(h, ".home.arpa")
}

// IsForbiddenPublicHost reports whether host is an internal hostname or a
// non-public / non-canonical IP literal (for synchronous URL validation).
func IsForbiddenPublicHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if IsInternalHostname(h) {
		return true
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return !IsPublicAddr(ip)
	}
	if parsedIP := net.ParseIP(h); parsedIP != nil {
		return !IsPublicIP(parsedIP)
	}
	return false
}

// ResolvePublicAddrs resolves host using resolve (or net.DefaultResolver when nil)
// and verifies that every returned address is globally routable and public.
func ResolvePublicAddrs(ctx context.Context, host string, resolve func(context.Context, string) ([]netip.Addr, error)) ([]netip.Addr, error) {
	if IsInternalHostname(host) {
		return nil, ErrNonPublicTarget
	}
	var (
		addrs []netip.Addr
		err   error
	)
	if resolve != nil {
		addrs, err = resolve(ctx, host)
	} else if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		addrs = []netip.Addr{ip.Unmap()}
	} else {
		var raw []net.IPAddr
		raw, err = net.DefaultResolver.LookupIPAddr(ctx, host)
		if err == nil {
			addrs = make([]netip.Addr, 0, len(raw))
			for _, ipAddr := range raw {
				if addr, ok := netip.AddrFromSlice(ipAddr.IP); ok {
					addrs = append(addrs, addr.Unmap())
				}
			}
		}
	}
	if err != nil || len(addrs) == 0 {
		return nil, ErrResolveFailed
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		u := a.Unmap()
		if !IsPublicAddr(u) {
			return nil, ErrNonPublicTarget
		}
		out = append(out, u)
	}
	return out, nil
}

// DialConfig controls DNS-pinned outbound dialing behavior.
type DialConfig struct {
	AllowPrivate   bool
	DialTimeout    time.Duration
	KeepAlive      time.Duration
	ResolveTimeout time.Duration
	Resolver       func(ctx context.Context, host string) ([]netip.Addr, error)
}

// NewPinnedDialContext returns a DialContext function that prevents DNS rebinding
// by resolving and validating all returned IPs against IsPublicAddr before dialing.
func NewPinnedDialContext(cfg DialConfig) func(ctx context.Context, network, addr string) (net.Conn, error) {
	timeout := cfg.DialTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: cfg.KeepAlive,
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if cfg.AllowPrivate {
			return dialer.DialContext(ctx, network, addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, ErrInvalidAddress
		}
		resolveCtx := ctx
		var cancel context.CancelFunc
		if cfg.ResolveTimeout > 0 {
			resolveCtx, cancel = context.WithTimeout(ctx, cfg.ResolveTimeout)
		}
		ips, err := ResolvePublicAddrs(resolveCtx, host, cfg.Resolver)
		if cancel != nil {
			cancel()
		}
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
		}
		return nil, ErrDialFailed
	}
}

// NoRedirects refuses all HTTP redirects by returning http.ErrUseLastResponse.
func NoRedirects(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}
