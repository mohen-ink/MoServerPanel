package security

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// NormalizeIP parses a raw IP string (optionally with :port, [brackets], %zone,
// or ::ffff: IPv4-mapped IPv6 prefix) and returns the canonical unmapped netip.Addr.
func NormalizeIP(raw string) (netip.Addr, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || strings.EqualFold(s, "local") || strings.EqualFold(s, "unknown") {
		return netip.Addr{}, "", false
	}

	// Handle [ipv6]:port or ipv4:port
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")

	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, "", false
	}
	addr = addr.Unmap().WithZone("")
	return addr, addr.String(), true
}

// NormalizeTarget validates and normalizes an IP address or CIDR prefix.
// Rejects unspecified / wildcard targets such as 0.0.0.0/0 or ::/0 to prevent accidental full lockout.
func NormalizeTarget(raw string) (canonical string, isCIDR bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false, errors.New("IP 或网段不能为空")
	}

	if strings.Contains(s, "/") {
		p, parseErr := netip.ParsePrefix(s)
		if parseErr != nil {
			return "", false, fmt.Errorf("无效的网段 CIDR: %s", s)
		}
		p = p.Masked()
		if p.Bits() == 0 {
			return "", false, errors.New("不允许使用 /0 全网通配网段")
		}
		addr := p.Addr().Unmap().WithZone("")
		if p.Addr().Is4In6() {
			bits := p.Bits() - 96
			if bits <= 0 {
				return "", false, errors.New("不允许使用过大的 IPv4 映射网段")
			}
			p = netip.PrefixFrom(addr, bits).Masked()
		}
		return p.String(), true, nil
	}

	addr, norm, ok := NormalizeIP(s)
	if !ok {
		return "", false, fmt.Errorf("无效的 IP 地址: %s", s)
	}
	if addr.IsUnspecified() {
		return "", false, fmt.Errorf("不支持未指定地址: %s", s)
	}
	return norm, false, nil
}

// IsLoopbackOrUnspecified reports whether addr is loopback (127.0.0.0/8, ::1) or unspecified.
func IsLoopbackOrUnspecified(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	a := addr.Unmap()
	return a.IsLoopback() || a.IsUnspecified()
}

// IsPrivateOrLinkLocal reports whether addr is RFC1918 / RFC4193 private or link-local unicast.
func IsPrivateOrLinkLocal(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	return a.IsPrivate() || a.IsLinkLocalUnicast()
}

// TargetContainsIP checks whether target (single IP or CIDR) contains addr.
func TargetContainsIP(target string, addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap().WithZone("")
	if strings.Contains(target, "/") {
		p, err := netip.ParsePrefix(target)
		if err != nil {
			return false
		}
		return p.Contains(addr)
	}
	tAddr, err := netip.ParseAddr(target)
	if err != nil {
		return false
	}
	return tAddr.Unmap() == addr
}

// TargetCoversLoopback checks whether target (IP or CIDR) covers 127.0.0.1 or ::1.
func TargetCoversLoopback(target string) bool {
	return TargetContainsIP(target, netip.MustParseAddr("127.0.0.1")) ||
		TargetContainsIP(target, netip.MustParseAddr("::1"))
}

// TargetsOverlap checks whether two IP/CIDR targets intersect.
func TargetsOverlap(a, b string) bool {
	pa, errA := targetToPrefix(a)
	pb, errB := targetToPrefix(b)
	if errA != nil || errB != nil {
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	return pa.Overlaps(pb)
}

func targetToPrefix(target string) (netip.Prefix, error) {
	if strings.Contains(target, "/") {
		p, err := netip.ParsePrefix(target)
		if err != nil {
			return netip.Prefix{}, err
		}
		return p.Masked(), nil
	}
	addr, err := netip.ParseAddr(target)
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap().WithZone("")
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// FormatWinFirewallAddr formats a canonical IP/CIDR into the dotted-mask form
// Windows INetFwRule.RemoteAddresses returns for IPv4 so comparisons are deterministic.
func FormatWinFirewallAddr(target string) string {
	if strings.Contains(target, "/") {
		p, err := netip.ParsePrefix(target)
		if err != nil {
			return target
		}
		p = p.Masked()
		if p.Addr().Is4() {
			mask := net.CIDRMask(p.Bits(), 32)
			return fmt.Sprintf("%s/%d.%d.%d.%d", p.Addr().String(), mask[0], mask[1], mask[2], mask[3])
		}
		return p.String()
	}
	addr, err := netip.ParseAddr(target)
	if err != nil {
		return target
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String() + "/255.255.255.255"
	}
	return addr.String()
}
