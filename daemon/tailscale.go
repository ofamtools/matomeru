package daemon

import (
	"net"
	"net/http"
	"strconv"
	"strings"
)

// Tailscale hands every node an address in these two ranges: the CGNAT IPv4
// block and its own IPv6 ULA prefix.
var (
	tailscaleV4 = mustParseCIDR("100.64.0.0/10")
	tailscaleV6 = mustParseCIDR("fd7a:115c:a1e0::/48")
)

func mustParseCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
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

// IsAllowedRemoteIP reports whether a client at ip may use the web server:
// only this host (loopback) and Tailscale peers. LAN and WAN addresses are
// refused.
func IsAllowedRemoteIP(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || IsTailscaleIP(ip))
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

// pickTailscaleIP prefers the IPv4 address and falls back to the IPv6 one.
func pickTailscaleIP(addrs []net.Addr) net.IP {
	var v6 net.IP
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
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
