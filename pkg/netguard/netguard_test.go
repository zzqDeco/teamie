package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"
)

func TestPublicAddressAndIPClassification(t *testing.T) {
	publicAddrs := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"192.88.99.1", // Used by deterministic Linux CI loopback alias
		"2606:4700:4700::1111",
		"::ffff:1.1.1.1",
	}
	for _, raw := range publicAddrs {
		addr := netip.MustParseAddr(raw)
		if !IsPublicAddr(addr) {
			t.Errorf("expected %s to be public", raw)
		}
		if !IsPublicIP(net.ParseIP(raw)) {
			t.Errorf("expected net.IP %s to be public", raw)
		}
	}

	deniedAddrs := []string{
		"0.0.0.0",
		"10.0.0.1",
		"100.64.0.1",
		"127.0.0.1",
		"169.254.169.254",
		"172.16.0.1",
		"192.0.0.1",
		"192.0.2.1",
		"192.168.1.1",
		"198.18.0.1",
		"198.51.100.1",
		"203.0.113.1",
		"224.0.0.1",
		"240.0.0.1",
		"::",
		"::1",
		"::ffff:127.0.0.1",
		"::ffff:10.0.0.1",
		"64:ff9b::1.1.1.1",
		"100::1",
		"2001:db8::1",
		"2002:c000:0201::1",
		"fc00::1",
		"fe80::1",
		"ff02::1",
	}
	for _, raw := range deniedAddrs {
		addr := netip.MustParseAddr(raw)
		if IsPublicAddr(addr) {
			t.Errorf("expected %s to be denied", raw)
		}
		if IsPublicIP(net.ParseIP(raw)) {
			t.Errorf("expected net.IP %s to be denied", raw)
		}
	}
	if IsPublicAddr(netip.Addr{}) || IsPublicIP(nil) {
		t.Fatal("zero/nil addresses must not be public")
	}
}

func TestInternalHostnameAndForbiddenHostChecks(t *testing.T) {
	internal := []string{
		"", "localhost", "LOCALHOST.", "postgres", "redis", "chat", "identity",
		"realtime", "marketplace", "push", "agent-control", "agent-runtime",
		"llm-gateway", "sandbox", "caddy", "web",
		"chat-canary", "web-canary.",
		"api.localhost", "service.local", "db.internal", "router.home.arpa",
	}
	for _, h := range internal {
		if !IsInternalHostname(h) || !IsForbiddenPublicHost(h) {
			t.Errorf("expected %q to be rejected as internal host", h)
		}
	}

	allowed := []string{
		"example.com",
		"app-canary.example.com",
		"fcm.googleapis.com",
		"1.1.1.1",
	}
	for _, h := range allowed {
		if IsInternalHostname(h) || IsForbiddenPublicHost(h) {
			t.Errorf("expected %q to be allowed as public host", h)
		}
	}
	if !IsForbiddenPublicHost("127.0.0.1") || !IsForbiddenPublicHost("100.64.0.1") {
		t.Fatal("private IP literals must be rejected")
	}
}

func TestResolvePublicAddrsAndPinnedDialRejectsMixedPrivateResolution(t *testing.T) {
	ctx := context.Background()
	_, err := ResolvePublicAddrs(ctx, "mixed.example.com", func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{
			netip.MustParseAddr("1.1.1.1"),
			netip.MustParseAddr("10.0.0.5"),
		}, nil
	})
	if !errors.Is(err, ErrNonPublicTarget) {
		t.Fatalf("expected ErrNonPublicTarget on mixed resolution, got %v", err)
	}

	dial := NewPinnedDialContext(DialConfig{
		Resolver: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
	})
	if _, err := dial(ctx, "tcp", "rebind.example.com:443"); !errors.Is(err, ErrNonPublicTarget) {
		t.Fatalf("expected ErrNonPublicTarget from pinned dialer, got %v", err)
	}

	if err := NoRedirects(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("expected http.ErrUseLastResponse, got %v", err)
	}
}
