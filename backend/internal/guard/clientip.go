// Package guard protects the app from abuse: it finds the real client IP, applies rate limits,
// blocks IPs (by hand or automatically) and, optionally, refuses countries.
package guard

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP finds the visitor's address. X-Forwarded-For is only believed when the connection comes
// from a trusted proxy, and then it is read from the right: the first address that isn't itself a
// trusted proxy is the client. So a visitor can't pick their own IP by sending the header.
func ClientIP(r *http.Request, trusted []netip.Prefix) netip.Addr {
	peer := parseAddr(r.RemoteAddr)
	if !peer.IsValid() || !inAny(peer, trusted) {
		return peer
	}
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(h, ",")...)
	}
	client := peer
	for i := len(hops) - 1; i >= 0; i-- {
		a := parseAddr(strings.TrimSpace(hops[i]))
		if !a.IsValid() {
			break // garbage: stop at the last address we could trust
		}
		client = a
		if !inAny(a, trusted) {
			break
		}
	}
	return client
}

func parseAddr(s string) netip.Addr {
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	a, err := netip.ParseAddr(strings.Trim(s, "[]"))
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

func inAny(a netip.Addr, list []netip.Prefix) bool {
	for _, p := range list {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
