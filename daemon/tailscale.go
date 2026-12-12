package daemon

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
)

// Tailscale hands every node an address in these two ranges: the CGNAT IPv4
// block and its own IPv6 ULA prefix.
var (
	tailscaleV4 = mustParseCIDR("100.64.0.0/10")
	tailscaleV6 = mustParseCIDR("fd7a:115c:a1e0::/48")

	lanPrefixes = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("fe80::/10"),
	}
	lanDetectV4 = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
	}
	lanDetectV6 = netip.MustParsePrefix("fc00::/7")
)

func mustParseCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

func netipAddr(ip net.IP) (netip.Addr, bool) {
	if ip == nil {
		return netip.Addr{}, false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

// IsTailscaleIP reports whether ip is a Tailscale address.
func IsTailscaleIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		return tailscaleV4.Contains(v4)
	}
	return tailscaleV6.Contains(ip)
}

// IsLANIP reports whether ip is a private LAN address: RFC1918 IPv4
// (10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16), IPv6 ULA (fc00::/7), or IPv6
// link-local (fe80::/10).
func IsLANIP(ip net.IP) bool {
	addr, ok := netipAddr(ip)
	if !ok {
		return false
	}
	return isLANAddr(addr)
}

func isLANAddr(addr netip.Addr) bool {
	for _, p := range lanPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// IsAllowedRemoteIP reports whether a client at ip may use the web server:
// only this host (loopback) and Tailscale peers. LAN and WAN addresses are
// refused.
func IsAllowedRemoteIP(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || IsTailscaleIP(ip))
}

// AccessOptions configures an opt-in IP allow-list for a web listener.
// Its zero value matches TailscaleAccessMiddleware: loopback and Tailscale
// peers only.
type AccessOptions struct {
	// AllowLAN permits private LAN addresses (RFC1918, IPv6 ULA fc00::/7,
	// IPv6 link-local fe80::/10) in addition to loopback and Tailscale peers.
	AllowLAN bool
	// AllowCIDRs permits clients matching any listed prefix in addition to
	// loopback and Tailscale peers.
	AllowCIDRs []netip.Prefix
}

// Allows reports whether a client at ip is permitted under opts.
func (opts AccessOptions) Allows(ip net.IP) bool {
	if IsAllowedRemoteIP(ip) {
		return true
	}
	addr, ok := netipAddr(ip)
	if !ok {
		return false
	}
	if opts.AllowLAN && isLANAddr(addr) {
		return true
	}
	for _, p := range opts.AllowCIDRs {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// ParseAllowCIDRs parses a comma-separated list of IP addresses or CIDR
// prefixes. Bare IP addresses are treated as /32 (IPv4) or /128 (IPv6).
func ParseAllowCIDRs(raw string) ([]netip.Prefix, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		if strings.Contains(tok, "/") {
			p, err := netip.ParsePrefix(tok)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", tok, err)
			}
			if p.Addr().Is4In6() && p.Bits() >= 96 {
				p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
			}
			out = append(out, p.Masked())
			continue
		}
		addr, err := netip.ParseAddr(tok)
		if err != nil {
			return nil, fmt.Errorf("invalid IP or CIDR %q: %w", tok, err)
		}
		addr = addr.WithZone("").Unmap()
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

// remoteIP is the address of the TCP peer. It reads r.RemoteAddr only:
// X-Forwarded-For and X-Real-IP are set by the client and prove nothing.
func remoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i] // drop an IPv6 zone
	}
	return net.ParseIP(host)
}

func remoteGuard(next http.Handler, allowed func(net.IP) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed(remoteIP(r)) {
			http.Error(w, "403 Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// TailscaleAccessMiddleware answers 403 Forbidden to every client that is
// neither this host nor a Tailscale peer.
func TailscaleAccessMiddleware(next http.Handler) http.Handler {
	return remoteGuard(next, IsAllowedRemoteIP)
}

// AccessMiddleware answers 403 Forbidden to every client outside opts.
// With zero AccessOptions, it matches TailscaleAccessMiddleware.
func AccessMiddleware(next http.Handler, opts AccessOptions) http.Handler {
	return remoteGuard(next, opts.Allows)
}

// LoopbackOnlyMiddleware answers 403 Forbidden to every client that is not
// this host, Tailscale peers included. It guards /mcp.
func LoopbackOnlyMiddleware(next http.Handler) http.Handler {
	return remoteGuard(next, func(ip net.IP) bool { return ip != nil && ip.IsLoopback() })
}

// DetectTailscaleIP returns this host's Tailscale address, or nil when it has
// none. It reads the local interface addresses and runs no command.
func DetectTailscaleIP() net.IP {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	return pickTailscaleIP(addrs)
}

// DetectLANIP returns this host's private LAN address (preferring RFC1918
// IPv4, falling back to non-Tailscale IPv6 ULA), or nil when it has none.
// It inspects active non-loopback interfaces and runs no command.
func DetectLANIP() net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var addrs []net.Addr
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if a, err := iface.Addrs(); err == nil {
			addrs = append(addrs, a...)
		}
	}
	return pickLANIP(addrs)
}

func addrIP(a net.Addr) net.IP {
	switch v := a.(type) {
	case *net.IPNet:
		return v.IP
	case *net.IPAddr:
		return v.IP
	}
	return nil
}

// pickTailscaleIP prefers the IPv4 address and falls back to the IPv6 one.
func pickTailscaleIP(addrs []net.Addr) net.IP {
	var v6 net.IP
	for _, a := range addrs {
		ip := addrIP(a)
		if !IsTailscaleIP(ip) {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			return v4
		}
		if v6 == nil {
			v6 = ip
		}
	}
	return v6
}

// pickLANIP prefers an RFC1918 IPv4 address and falls back to a non-Tailscale
// IPv6 ULA address. Loopback, Tailscale, link-local, and public addresses are
// ignored so the returned IP is usable in a LAN URL from another device.
func pickLANIP(addrs []net.Addr) net.IP {
	var v6 net.IP
	for _, a := range addrs {
		ip := addrIP(a)
		if ip == nil || ip.IsLoopback() || IsTailscaleIP(ip) {
			continue
		}
		addr, ok := netipAddr(ip)
		if !ok {
			continue
		}
		for _, p := range lanDetectV4 {
			if p.Contains(addr) {
				return ip.To4()
			}
		}
		if v6 == nil && lanDetectV6.Contains(addr) {
			v6 = ip
		}
	}
	return v6
}

// listenTailscale binds the web listener on the Tailscale address: on port
// (the primary HTTP listener's) when it is free there, on any port otherwise.
func listenTailscale(ip net.IP, port int) (net.Listener, error) {
	if port > 0 {
		if ln, err := net.Listen("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port))); err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
}
