package httpclient

import "net/netip"

// PublicIP returns true when s is a valid, globally routable IP address
// suitable as the target of an outbound connection (anti-SSRF).
//
// It rejects every non-globally-routable block in the IANA Special-Purpose
// Address Registry — not just RFC 1918 / RFC 4193 — and, critically, decodes
// IPv6 transition forms (IPv4-mapped, IPv4-compatible, 6to4, NAT64, Teredo,
// ISATAP) to their embedded IPv4 and re-checks that. net.IP.IsPrivate alone is
// unsafe as a standalone SSRF control: it ignores these embedding mechanisms,
// which has produced multiple bypass CVEs (see golang/go#79925).
func PublicIP(s string) bool {
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return false
	}
	return isPublicAddr(addr)
}

// nonPublicPrefixes enumerates the IANA Special-Purpose Address Registry blocks
// that are not globally routable and must never be an outbound-connection
// target. It is a superset of net.IP.IsPrivate (which covers only RFC 1918 /
// RFC 4193). Built once at init; netip.MustParsePrefix panics only on a
// malformed compile-time constant.
var nonPublicPrefixes = func() []netip.Prefix {
	raw := []string{
		// IPv4.
		"0.0.0.0/8",       // "this host on this network" (RFC 1122)
		"10.0.0.0/8",      // private (RFC 1918)
		"100.64.0.0/10",   // CGNAT / shared address space (RFC 6598)
		"127.0.0.0/8",     // loopback
		"169.254.0.0/16",  // link-local (incl. cloud metadata 169.254.169.254)
		"172.16.0.0/12",   // private (RFC 1918)
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // TEST-NET-1, documentation
		"192.88.99.0/24",  // 6to4 relay anycast (deprecated, RFC 7526)
		"192.168.0.0/16",  // private (RFC 1918)
		"198.18.0.0/15",   // benchmarking (RFC 2544)
		"198.51.100.0/24", // TEST-NET-2, documentation
		"203.0.113.0/24",  // TEST-NET-3, documentation
		"224.0.0.0/4",     // multicast
		"240.0.0.0/4",     // reserved / future use (incl. 255.255.255.255)
		// IPv6.
		"::/96",          // IPv4-compatible (deprecated) — covers ::, ::1
		"64:ff9b:1::/48", // NAT64 local-use (RFC 8215)
		"100::/64",       // discard-only (RFC 6666)
		"2001::/23",      // IETF protocol assignments (incl. Teredo 2001::/32)
		"2001:db8::/32",  // documentation
		"fc00::/7",       // unique local (RFC 4193)
		"fe80::/10",      // link-local unicast
		"fec0::/10",      // site-local (deprecated, RFC 3879)
		"ff00::/8",       // multicast
	}
	out := make([]netip.Prefix, len(raw))
	for i, s := range raw {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}()

// isPublicAddr reports whether addr is globally routable. It collapses
// IPv4-mapped forms, recurses into IPv6 transition addresses that embed an
// IPv4 destination (a v6 wrapper is only as public as the v4 it hides), then
// rejects any address inside a non-public special-purpose block.
func isPublicAddr(addr netip.Addr) bool {
	// Unmap ::ffff:a.b.c.d to its v4 form; drop any zone so prefix membership
	// checks work (netip.Prefix.Contains returns false for zoned addresses).
	addr = addr.Unmap().WithZone("")

	if addr.Is6() {
		if v4, ok := embeddedV4(addr); ok {
			return isPublicAddr(v4)
		}
	}

	for _, p := range nonPublicPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

// embeddedV4 extracts the IPv4 address embedded in an IPv6 transition address
// (6to4, NAT64 well-known prefix, ISATAP). ok is false when addr carries no
// embedded IPv4. IPv4-compatible (::/96) and Teredo are not decoded here —
// they are denied wholesale via nonPublicPrefixes.
func embeddedV4(addr netip.Addr) (_ netip.Addr, ok bool) {
	b := addr.As16()
	switch {
	case b[0] == 0x20 && b[1] == 0x02: // 2002::/16 — 6to4 (RFC 3056)
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	case isNAT64WKP(b): // 64:ff9b::/96 — NAT64 well-known prefix (RFC 6052)
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	case isISATAP(b): // ...:0:5efe:v4 / ...:200:5efe:v4 — ISATAP (RFC 5214)
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	}
	return netip.Addr{}, false
}

// isNAT64WKP reports whether b is in the NAT64 well-known prefix 64:ff9b::/96,
// whose low 32 bits carry the translated IPv4 destination (RFC 6052).
func isNAT64WKP(b [16]byte) bool {
	if b[0] != 0x00 || b[1] != 0x64 || b[2] != 0xff || b[3] != 0x9b {
		return false
	}
	for _, x := range b[4:12] {
		if x != 0 {
			return false
		}
	}
	return true
}

// isISATAP reports whether b's interface identifier is the ISATAP form
// (0000:5efe or 0200:5efe), whose low 32 bits carry the embedded IPv4
// (RFC 5214). The /64 prefix is unconstrained, so detection keys on the IID.
func isISATAP(b [16]byte) bool {
	if b[10] != 0x5e || b[11] != 0xfe {
		return false
	}
	return (b[8] == 0x00 || b[8] == 0x02) && b[9] == 0x00
}
