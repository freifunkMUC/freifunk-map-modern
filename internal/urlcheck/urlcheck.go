package urlcheck

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

// IsSafeURL checks that a URL is safe to fetch (blocks private IPs, metadata endpoints).
func IsSafeURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	if host == "" {
		return false
	}
	blocked := []string{"169.254.169.254", "metadata.google.internal", "100.100.100.200"}
	for _, b := range blocked {
		if host == b {
			return false
		}
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return !isBlocked(addr)
	}
	addrs, err := net.LookupHost(host)
	if err != nil {
		return true
	}
	for _, addr := range addrs {
		if pip := net.ParseIP(addr); pip != nil && isPrivateIP(pip) {
			return false
		}
	}
	return true
}

func isPrivateIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	return !ok || isBlocked(addr)
}

// Special-purpose ranges not covered by the netip predicates.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT, also used by VPNs
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"), // 6to4
	netip.MustParsePrefix("fec0::/10"),
}

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

func isBlocked(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	// NAT64 carries an IPv4 address: judge that one.
	if nat64.Contains(addr) {
		b := addr.As16()
		addr = netip.AddrFrom4([4]byte(b[12:]))
	}
	if !addr.IsValid() || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// DialControl is a net.Dialer.Control function that refuses non-public
// addresses. It sees the resolved address of every connection, so it also
// covers redirects and DNS answers that change after IsSafeURL.
func DialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("refusing to dial %q: %w", address, err)
	}
	if isBlocked(ap.Addr()) {
		return fmt.Errorf("refusing to dial non-public address %s", ap.Addr())
	}
	return nil
}

// IsHTTPS returns true if the URL uses HTTPS.
func IsHTTPS(rawURL string) bool {
	return strings.HasPrefix(rawURL, "https://")
}
