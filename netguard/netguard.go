// Package netguard keeps requests to customer-supplied addresses on the public
// internet. The check runs on the IP address a connection is about to use, so
// redirects and DNS names that resolve to an internal address are caught too.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"syscall"
	"time"
)

// ErrBlocked is returned for an address that is not on the public internet.
var ErrBlocked = errors.New("address is not on the public internet")

// AllowPrivate turns the check off. Set NETGUARD_ALLOW_PRIVATE=1 for tests and
// for local development against sites on the same machine, never in production.
var AllowPrivate = os.Getenv("NETGUARD_ALLOW_PRIVATE") == "1"

var blockedRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT, some cloud metadata
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), // these three embed an IPv4 address
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("fec0::/10"),
}

// PublicIP reports whether ip is an ordinary public address.
func PublicIP(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, r := range blockedRanges {
		if r.Contains(ip) {
			return false
		}
	}
	return true
}

// checkAddr decides whether a connection to addr ("ip:port") may be opened.
// This machine's own public address is open on the web ports only: its other
// ports belong to services a firewall hides from everyone but us.
func checkAddr(addr string) error {
	if AllowPrivate {
		return nil
	}
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrBlocked, addr)
	}
	if !PublicIP(ap.Addr()) {
		return fmt.Errorf("%w: %s", ErrBlocked, addr)
	}
	if ap.Port() != 80 && ap.Port() != 443 && isOwnIP(ap.Addr()) {
		return fmt.Errorf("%w: %s", ErrBlocked, addr)
	}
	return nil
}

func isOwnIP(ip netip.Addr) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	ip = ip.Unmap().WithZone("")
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if own, ok := netip.AddrFromSlice(n.IP); ok && own.Unmap() == ip {
				return true
			}
		}
	}
	return false
}

// Dialer opens connections to public addresses only.
func Dialer() *net.Dialer {
	return &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   func(_, address string, _ syscall.RawConn) error { return checkAddr(address) },
	}
}

// Transport is an HTTP transport that reaches public addresses only. It
// ignores proxy settings: a proxy would do the name lookup out of our sight.
func Transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = Dialer().DialContext
	return t
}

// CheckSiteURL validates the address of a customer's site when it is saved. A
// name that does not resolve yet passes: connections are checked again anyway.
func CheckSiteURL(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("url must be a full http or https address")
	}
	if AllowPrivate {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return nil
	}
	for _, ip := range ips {
		if !PublicIP(ip) {
			return errors.New("url must point to a public website")
		}
	}
	return nil
}
