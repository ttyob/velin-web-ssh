package tailnet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ttyob/jeex-terminal/internal/config"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
)

func TestManagerIsDisabledUntilApplied(t *testing.T) {
	manager, err := New(config.Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if manager.Enabled() {
		t.Fatal("Tailscale manager started before settings were applied")
	}
	if err := manager.Apply(Settings{}); err != nil {
		t.Fatal(err)
	}
	status, err := manager.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Enabled || status.State != "disabled" {
		t.Fatalf("status=%+v", status)
	}
}

func TestIngressAddressUsesConfiguredPort(t *testing.T) {
	for _, test := range []struct {
		configured string
		fallback   int
		want       string
	}{
		{"0.0.0.0:8377", 9999, ":8377"},
		{"127.0.0.1:9443", 9999, ":9443"},
		{"invalid", 8377, ":8377"},
		{"invalid", 0, ":8377"},
	} {
		if got := IngressAddress(test.configured, test.fallback); got != test.want {
			t.Errorf("IngressAddress(%q, %d)=%q, want %q", test.configured, test.fallback, got, test.want)
		}
	}
	if got := Port(":8377"); got != 8377 {
		t.Fatalf("Port(:8377)=%d", got)
	}
}

func TestManagerNotifiesOnApplyAndClose(t *testing.T) {
	manager, err := New(config.Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	manager.SetOnChange(func() { calls++ })
	if err := manager.Apply(Settings{}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("Apply notifications=%d, want 1", calls)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("Close notifications=%d, want 2", calls)
	}
}

func TestMemberRouteAndPublicFields(t *testing.T) {
	handshake := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	users := map[tailcfg.UserID]tailcfg.UserProfile{
		7: {ID: 7, LoginName: "owner@example.com", DisplayName: "Owner"},
	}
	tests := []struct {
		name  string
		peer  *ipnstate.PeerStatus
		route string
	}{
		{"self", &ipnstate.PeerStatus{ID: "self", HostName: "velin", Online: true}, "self"},
		{"direct", &ipnstate.PeerStatus{ID: "a", HostName: "phone", Online: true, CurAddr: "10.0.0.2:41641", Relay: "tok"}, "direct"},
		{"derp", &ipnstate.PeerStatus{ID: "b", HostName: "laptop", Online: true, Relay: "hkg"}, "derp"},
		{"peer relay", &ipnstate.PeerStatus{ID: "c", HostName: "nas", Online: true, PeerRelay: "100.64.0.9:41641:vni:1"}, "peer-relay"},
		{"waiting", &ipnstate.PeerStatus{ID: "d", HostName: "tablet", Online: true, Active: true}, "waiting"},
		{"idle", &ipnstate.PeerStatus{ID: "e", HostName: "idle", Online: true}, "idle"},
		{"offline", &ipnstate.PeerStatus{ID: "f", HostName: "offline", Online: false, Relay: "hkg"}, "offline"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.peer.UserID = 7
			test.peer.DNSName = test.peer.HostName + ".tail123.ts.net."
			test.peer.TailscaleIPs = []netip.Addr{netip.MustParseAddr("100.64.0.4")}
			test.peer.LastHandshake = handshake
			member := memberFromPeer(test.peer, users, test.route == "self")
			if member == nil {
				t.Fatal("member is nil")
			}
			if member.Route != test.route {
				t.Fatalf("route=%q, want %q", member.Route, test.route)
			}
			if member.User != "owner@example.com" {
				t.Fatalf("user=%q", member.User)
			}
			if member.DNSName != test.peer.HostName+".tail123.ts.net" {
				t.Fatalf("dnsName=%q", member.DNSName)
			}
			if member.LastHandshake == nil || !member.LastHandshake.Equal(handshake) {
				t.Fatalf("lastHandshake=%v", member.LastHandshake)
			}
		})
	}
}

type dialCall struct {
	route   string
	network string
	address string
}

func TestDialContextPrefersDirectForLocalAddress(t *testing.T) {
	manager, calls := testDialManager(false, nil)
	conn, err := manager.DialContext(context.Background(), "tcp", "192.168.100.10:22")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	assertRoutes(t, calls, "direct")
}

func TestDialContextFallsBackToTailscaleForLocalAddress(t *testing.T) {
	manager, calls := testDialManager(true, map[string]error{"direct": errors.New("no route")})
	conn, err := manager.DialContext(context.Background(), "tcp", "192.168.100.10:22")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	assertRoutes(t, calls, "direct", "tailscale")
}

func TestDialContextPrefersTailscaleForPublicAddress(t *testing.T) {
	manager, calls := testDialManager(true, nil)
	conn, err := manager.DialContext(context.Background(), "tcp", "example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	assertRoutes(t, calls, "tailscale")
}

func TestDialContextFallsBackToDirectForPublicAddress(t *testing.T) {
	manager, calls := testDialManager(true, map[string]error{"tailscale": errors.New("tailnet offline")})
	conn, err := manager.DialContext(context.Background(), "tcp", "203.0.113.8:443")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	assertRoutes(t, calls, "tailscale", "direct")
}

func TestDialContextUsesOnlyDirectWhenTailscaleIsDisabled(t *testing.T) {
	manager, calls := testDialManager(false, nil)
	conn, err := manager.DialContext(context.Background(), "tcp", "example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	assertRoutes(t, calls, "direct")
}

func TestDialContextStopsAfterCancellation(t *testing.T) {
	manager, calls := testDialManager(true, nil)
	manager.directDial = func(ctx context.Context, network, address string) (net.Conn, error) {
		*calls = append(*calls, dialCall{route: "direct", network: network, address: address})
		<-ctx.Done()
		time.Sleep(15 * time.Millisecond)
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := manager.DialContext(ctx, "tcp", "10.0.0.2:22")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error=%v, want context deadline exceeded", err)
	}
	assertRoutes(t, calls, "direct")
}

func TestIsLocalAddress(t *testing.T) {
	for _, test := range []struct {
		address string
		local   bool
	}{
		{"192.168.100.10:22", true},
		{"10.1.2.3:22", true},
		{"172.16.0.2:22", true},
		{"[fd00::1]:22", true},
		{"[fe80::1%eth0]:22", true},
		{"8.8.8.8:53", false},
		{"example.com:443", false},
	} {
		if got := isLocalAddress(test.address); got != test.local {
			t.Errorf("isLocalAddress(%q)=%v, want %v", test.address, got, test.local)
		}
	}
}

func testDialManager(enabled bool, failures map[string]error) (*Manager, *[]dialCall) {
	calls := &[]dialCall{}
	manager := &Manager{enabled: enabled}
	manager.directDial = recordingDial("direct", calls, failures)
	if enabled {
		manager.tailDial = recordingDial("tailscale", calls, failures)
	}
	return manager, calls
}

func recordingDial(route string, calls *[]dialCall, failures map[string]error) dialFunc {
	return func(_ context.Context, network, address string) (net.Conn, error) {
		*calls = append(*calls, dialCall{route: route, network: network, address: address})
		if err := failures[route]; err != nil {
			return nil, err
		}
		client, server := net.Pipe()
		_ = server.Close()
		return client, nil
	}
}

func assertRoutes(t *testing.T, calls *[]dialCall, want ...string) {
	t.Helper()
	got := make([]string, 0, len(*calls))
	for _, call := range *calls {
		if call.network != "tcp" || !strings.Contains(call.address, ":") {
			t.Errorf("unexpected dial call: %+v", call)
		}
		got = append(got, call.route)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("routes=%v, want %v", got, want)
	}
}
