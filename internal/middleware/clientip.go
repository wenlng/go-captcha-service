/**
 * @Author Awen
 * @Date 2025/04/04
 * @Email wengaolng@gmail.com
 **/

package middleware

import (
	"fmt"
	"net"
	"net/http"
	"strings"
)

// ParseTrustedProxies parses a list of IP addresses and CIDR ranges.
func ParseTrustedProxies(list []string) ([]*net.IPNet, error) {
	nets := make([]*net.IPNet, 0, len(list))
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !strings.Contains(item, "/") {
			ip := net.ParseIP(item)
			if ip == nil {
				return nil, fmt.Errorf("invalid trusted proxy: %q", item)
			}
			bits := 128
			if ip4 := ip.To4(); ip4 != nil {
				ip, bits = ip4, 32
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, n, err := net.ParseCIDR(item)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy: %q", item)
		}
		nets = append(nets, n)
	}
	return nets, nil
}

func isTrustedProxy(ip net.IP, trusted []*net.IPNet) bool {
	for _, n := range trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// ClientIP returns the IP address of the client that sent r.
//
// The X-Forwarded-For header is honoured only when the direct peer
// (r.RemoteAddr) is a trusted proxy. In that case the header is read from
// right to left and the first address that is not a trusted proxy is the
// client: entries further left were supplied by the client itself and can
// be forged. Without trusted proxies the peer address is always used.
func ClientIP(r *http.Request, trusted []*net.IPNet) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(host)
	if peer == nil {
		return host
	}
	if len(trusted) == 0 || !isTrustedProxy(peer, trusted) {
		return peer.String()
	}

	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for _, hop := range strings.Split(h, ",") {
			if hop = strings.TrimSpace(hop); hop != "" {
				hops = append(hops, hop)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		ip := parseForwardedHop(hops[i])
		if ip == nil {
			// A malformed hop means the chain cannot be trusted past this point.
			break
		}
		if !isTrustedProxy(ip, trusted) {
			return ip.String()
		}
	}
	// Every hop is a trusted proxy, or the header is missing or malformed:
	// fall back to the direct peer.
	return peer.String()
}

// parseForwardedHop parses one X-Forwarded-For entry. Besides a bare IP it
// accepts the "ip:port", "[ipv6]:port" and "[ipv6]" forms some proxies emit.
func parseForwardedHop(hop string) net.IP {
	if ip := net.ParseIP(hop); ip != nil {
		return ip
	}
	if host, _, err := net.SplitHostPort(hop); err == nil {
		return net.ParseIP(host)
	}
	if strings.HasPrefix(hop, "[") && strings.HasSuffix(hop, "]") {
		return net.ParseIP(hop[1 : len(hop)-1])
	}
	return nil
}

// RateLimitKey returns the key a client IP is rate limited under. IPv6
// clients are grouped by /64, because a single host usually controls a whole
// /64 and could otherwise rotate addresses to get fresh buckets.
func RateLimitKey(ip string) string {
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.To4() != nil {
		return ip
	}
	return parsed.Mask(net.CIDRMask(64, 128)).String() + "/64"
}
