package daemon

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
)

func TestIsAllowedRemoteIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"127.0.0.1":           true,
		"::1":                 true,
		"100.64.0.1":          true,
		"100.100.20.30":       true,
		"100.127.255.255":     true,
		"::ffff:100.64.0.5":   true,
		"fd7a:115c:a1e0::1":   true,
		"fd7a:115c:a1e0:ab::": true,
		"100.63.255.255":      false,
		"100.128.0.0":         false,
		"192.168.1.10":        false,
		"10.0.0.2":            false,
		"172.16.0.1":          false,
		"8.8.8.8":             false,
		"fd7a:115c:a1e1::1":   false,
		"fe80::1":             false,
		"2001:db8::1":         false,
	} {
		if got := IsAllowedRemoteIP(net.ParseIP(ip)); got != want {
			t.Errorf("IsAllowedRemoteIP(%s) = %v, want %v", ip, got, want)
		}
	}
	if IsAllowedRemoteIP(nil) {
		t.Error("a nil IP must not be allowed")
	}
}

func TestAccessMiddlewares(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	status := func(h http.Handler, remote string, hdr map[string]string) int {
		req := httptest.NewRequest(http.MethodGet, "/md/", nil)
		req.RemoteAddr = remote
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	spoof := map[string]string{"X-Forwarded-For": "127.0.0.1", "X-Real-IP": "100.64.0.5"}

	ts := TailscaleAccessMiddleware(ok)
	for remote, want := range map[string]int{
		"127.0.0.1:5000":           http.StatusOK,
		"[::1]:5000":               http.StatusOK,
		"100.64.0.5:41000":         http.StatusOK,
		"[fd7a:115c:a1e0::9]:4100": http.StatusOK,
		"192.168.1.20:5000":        http.StatusForbidden,
		"203.0.113.7:5000":         http.StatusForbidden,
		"garbage":                  http.StatusForbidden,
	} {
		if got := status(ts, remote, nil); got != want {
			t.Errorf("tailscale guard, remote %s: status %d, want %d", remote, got, want)
		}
	}
	// Forwarding headers are the client's own claim and are never trusted.
	if got := status(ts, "192.168.1.20:5000", spoof); got != http.StatusForbidden {
		t.Errorf("tailscale guard trusted forwarding headers: status %d", got)
	}
	if got := status(ts, "10.0.0.50:5000", nil); got != http.StatusForbidden {
		t.Errorf("tailscale guard allowed 10.0.0.50: status %d", got)
	}

	// Zero AccessOptions matches TailscaleAccessMiddleware.
	def := AccessMiddleware(ok, AccessOptions{})
	for remote, want := range map[string]int{
		"127.0.0.1:5000":    http.StatusOK,
		"100.64.0.5:41000":  http.StatusOK,
		"10.0.0.50:5000":    http.StatusForbidden,
		"192.168.1.20:5000": http.StatusForbidden,
		"8.8.8.8:5000":      http.StatusForbidden,
	} {
		if got := status(def, remote, nil); got != want {
			t.Errorf("default AccessMiddleware, remote %s: status %d, want %d", remote, got, want)
		}
	}

	// AllowLAN permits RFC1918, IPv6 ULA, and link-local, while still refusing public IPs.
	lan := AccessMiddleware(ok, AccessOptions{AllowLAN: true})
	for remote, want := range map[string]int{
		"127.0.0.1:5000":           http.StatusOK,
		"[::1]:5000":               http.StatusOK,
		"100.64.0.5:41000":         http.StatusOK,
		"10.0.0.50:5000":           http.StatusOK,
		"192.168.1.20:5000":        http.StatusOK,
		"172.16.5.5:5000":          http.StatusOK,
		"172.31.255.1:5000":        http.StatusOK,
		"[::ffff:10.0.0.50]:5000":  http.StatusOK,
		"[fd12:3456:789a::1]:5000": http.StatusOK,
		"[fe80::1%en0]:5000":       http.StatusOK,
		"172.15.255.255:5000":      http.StatusForbidden,
		"172.32.0.1:5000":          http.StatusForbidden,
		"8.8.8.8:5000":             http.StatusForbidden,
		"203.0.113.5:5000":         http.StatusForbidden,
		"[2001:db8::1]:5000":       http.StatusForbidden,
		"garbage":                  http.StatusForbidden,
	} {
		if got := status(lan, remote, nil); got != want {
			t.Errorf("lan guard, remote %s: status %d, want %d", remote, got, want)
		}
	}
	if got := status(lan, "8.8.8.8:5000", spoof); got != http.StatusForbidden {
		t.Errorf("lan guard trusted forwarding headers: status %d", got)
	}

	// AllowCIDRs permits only matching IPs/subnets (plus loopback and Tailscale).
	cidrs, err := ParseAllowCIDRs("10.0.0.42, 192.168.50.0/24, fd00:1234::/64")
	if err != nil {
		t.Fatalf("ParseAllowCIDRs: %v", err)
	}
	cidrGuard := AccessMiddleware(ok, AccessOptions{AllowCIDRs: cidrs})
	for remote, want := range map[string]int{
		"127.0.0.1:5000":          http.StatusOK,
		"100.64.0.5:41000":        http.StatusOK,
		"10.0.0.42:5000":          http.StatusOK,
		"[::ffff:10.0.0.42]:5000": http.StatusOK,
		"192.168.50.99:5000":      http.StatusOK,
		"[fd00:1234::7]:5000":     http.StatusOK,
		"10.0.0.43:5000":          http.StatusForbidden,
		"192.168.1.20:5000":       http.StatusForbidden,
		"172.16.5.5:5000":         http.StatusForbidden,
		"8.8.8.8:5000":            http.StatusForbidden,
		"203.0.113.5:5000":        http.StatusForbidden,
	} {
		if got := status(cidrGuard, remote, nil); got != want {
			t.Errorf("cidr guard, remote %s: status %d, want %d", remote, got, want)
		}
	}

	lo := LoopbackOnlyMiddleware(ok)
	for remote, want := range map[string]int{
		"127.0.0.1:5000":    http.StatusOK,
		"[::1]:5000":        http.StatusOK,
		"100.64.0.5:41000":  http.StatusForbidden,
		"192.168.1.20:5000": http.StatusForbidden,
	} {
		if got := status(lo, remote, spoof); got != want {
			t.Errorf("loopback guard, remote %s: status %d, want %d", remote, got, want)
		}
	}
}

func TestPickTailscaleIP(t *testing.T) {
	ipnet := func(s string) net.Addr {
		ip, n, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		return n
	}
	lan, v6, v4 := ipnet("192.168.1.4/24"), ipnet("fd7a:115c:a1e0::5/128"), ipnet("100.101.102.103/32")
	if got := pickTailscaleIP([]net.Addr{lan, ipnet("127.0.0.1/8")}); got != nil {
		t.Errorf("no tailscale address: got %v", got)
	}
	if got := pickTailscaleIP([]net.Addr{lan, v6, v4}); got.String() != "100.101.102.103" {
		t.Errorf("IPv4 is preferred: got %v", got)
	}
	if got := pickTailscaleIP([]net.Addr{lan, v6}); got.String() != "fd7a:115c:a1e0::5" {
		t.Errorf("IPv6 fallback: got %v", got)
	}
}

func TestParseAllowCIDRsAndPickLANIP(t *testing.T) {
	if got, err := ParseAllowCIDRs(" , "); err != nil || len(got) != 0 {
		t.Errorf("empty ParseAllowCIDRs = %v, %v", got, err)
	}
	got, err := ParseAllowCIDRs("10.0.0.42, 10.0.0.99/24, ::ffff:192.168.1.5, fd00::1")
	if err != nil {
		t.Fatalf("ParseAllowCIDRs valid: %v", err)
	}
	want := []string{"10.0.0.42/32", "10.0.0.0/24", "192.168.1.5/32", "fd00::1/128"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Errorf("prefix[%d] = %s, want %s", i, got[i], want[i])
		}
	}
	for _, bad := range []string{"not-an-ip", "10.0.0.1/99", "10.0.0.1, nope"} {
		if _, err := ParseAllowCIDRs(bad); err == nil {
			t.Errorf("ParseAllowCIDRs(%q) succeeded, want error", bad)
		}
	}

	ipnet := func(s string) net.Addr {
		ip, n, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		return n
	}
	lo := ipnet("127.0.0.1/8")
	ts := ipnet("100.100.20.30/32")
	ts6 := ipnet("fd7a:115c:a1e0::5/128")
	ll := ipnet("fe80::1/64")
	pub := ipnet("203.0.113.5/24")
	ula := ipnet("fd12:3456:789a::4/64")
	lan := ipnet("10.0.0.250/24")

	if got := pickLANIP([]net.Addr{lo, ts, ts6, ll, pub}); got != nil {
		t.Errorf("no LAN address: got %v", got)
	}
	if got := pickLANIP([]net.Addr{lo, ts, ula, lan}); got.String() != "10.0.0.250" {
		t.Errorf("IPv4 LAN preferred: got %v", got)
	}
	if got := pickLANIP([]net.Addr{lo, ts, ts6, ll, ula}); got.String() != "fd12:3456:789a::4" {
		t.Errorf("IPv6 ULA fallback: got %v", got)
	}
}

func startTailscaleDaemon(t *testing.T, access bool) (*Server, string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mtm-ts-*")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	store, err := data.Open(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	srv, err := New(Config{
		SocketPath:        filepath.Join(dir, "mtm.sock"),
		MCPAddr:           "127.0.0.1:0",
		Store:             store,
		SchedulerInterval: -1,
		TailscaleAccess:   access,
		// Loopback stands in for the Tailscale address: its port is taken by
		// the primary listener, so this also covers the fallback to any port.
		DetectTailscaleIP: func() net.IP { return net.IPv4(127, 0, 0, 1) },
	})
	if err != nil {
		t.Fatalf("new daemon: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
	return srv, dir
}

func TestDaemonTailscaleWebListener(t *testing.T) {
	srv, dir := startTailscaleDaemon(t, true)
	tsURL := srv.TailscaleURL()
	if tsURL == "" || tsURL == srv.MCPURL() {
		t.Fatalf("TailscaleURL = %q (mcp %q)", tsURL, srv.MCPURL())
	}
	st, err := NewClient(srv.SocketPath()).Status(context.Background())
	if err != nil || st.TailscaleURL != tsURL {
		t.Fatalf("status TailscaleURL = %q, err %v, want %q", st.TailscaleURL, err, tsURL)
	}
	if err := os.WriteFile(filepath.Join(dir, "page.html"), []byte("<h1>page</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(u string) *http.Response {
		t.Helper()
		resp, err := client.Get(u)
		if err != nil {
			t.Fatalf("GET %s: %v", u, err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	// The Tailscale listener serves the web routes and nothing else.
	if resp := get(tsURL + "/md/files" + dir + "/page.html"); resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Errorf("tailscale /md/files: status %d ct %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp := get(tsURL + "/md/"); resp.StatusCode != http.StatusOK {
		t.Errorf("tailscale /md/: status %d", resp.StatusCode)
	}
	for _, p := range []string{"/mcp", "/mcp/pane-1", "/"} {
		if resp := get(tsURL + p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("tailscale listener served %s: status %d, want 404", p, resp.StatusCode)
		}
	}
	// /files/... is an alias of /md/files/... on both listeners.
	for _, base := range []string{tsURL, srv.MCPURL()} {
		resp := get(base + "/files" + dir + "/page.html?x=1")
		if want := "/md/files" + dir + "/page.html?x=1"; resp.StatusCode != http.StatusTemporaryRedirect || resp.Header.Get("Location") != want {
			t.Errorf("%s/files alias: status %d location %q, want %q", base, resp.StatusCode, resp.Header.Get("Location"), want)
		}
	}
	// The primary listener still serves MCP to this host.
	if resp := get(srv.MCPURL() + "/mcp"); resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
		t.Errorf("primary /mcp: status %d", resp.StatusCode)
	}
}

func TestDaemonTailscaleAccessOff(t *testing.T) {
	srv, _ := startTailscaleDaemon(t, false)
	if got := srv.TailscaleURL(); got != "" {
		t.Fatalf("TailscaleURL = %q with web.tailscaleAccess off", got)
	}
}

// An in-place upgrade does not hand the Tailscale listener over, so it must
// be closed before exec: the upgraded daemon binds the same port again.
func TestExecUpgradeClosesTailscaleListener(t *testing.T) {
	srv, _ := startTailscaleDaemon(t, true)
	addr := strings.TrimPrefix(srv.TailscaleURL(), "http://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial tailscale listener before upgrade: %v", err)
	}
	_ = conn.Close()

	execed := false
	srv.cfg.ExecFunc = func(string, []string, []string) error { execed = true; return nil }
	srv.execUpgrade("mtm", filepath.Join(t.TempDir(), "handoff.json"), nil)
	if !execed {
		t.Fatal("execUpgrade did not reach exec")
	}
	if conn, err := net.Dial("tcp", addr); err == nil {
		_ = conn.Close()
		t.Fatalf("tailscale listener %s still accepts connections after the upgrade closed it", addr)
	}
}
