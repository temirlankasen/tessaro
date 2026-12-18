package direct

import (
	"encoding/hex"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64, 0, 0}), 10), // RFC 6598 shared address space
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func publicIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip.To4())
	if !ok || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, block := range excluded {
		if block.Contains(addr) {
			return false
		}
	}
	return true
}

func filter(raw string, allow func(net.IP) bool) (string, int) {
	var lines []string
	count := 0
	for line := range strings.SplitSeq(raw, "\r\n") {
		if strings.HasPrefix(line, "a=candidate:") {
			f := strings.Fields(line)
			if len(f) < 8 || f[1] != "1" || !strings.EqualFold(f[2], "udp") || f[6] != "typ" || f[7] != "srflx" && f[7] != "host" {
				continue
			}
			addr, err := netip.ParseAddr(f[4])
			if err != nil || !addr.Is4() || !allow(addr.AsSlice()) {
				continue
			}
			port, err := strconv.ParseUint(f[5], 10, 16)
			if err != nil || port == 0 {
				continue
			}
			// Related addresses on srflx candidates can disclose a LAN address.
			line = strings.Join(f[:8], " ")
			count++
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\r\n"), count
}

// Valid constrains peer-supplied SDP before it reaches ICE. The same address
// policy is installed in Pion, including for peer-reflexive candidates.
func Valid(raw string) bool { return valid(raw, publicIP) }

func valid(raw string, allow func(net.IP) bool) bool {
	if len(raw) > 16<<10 || !strings.HasPrefix(raw, "v=0\r\n") || !strings.HasSuffix(raw, "\r\n") {
		return false
	}
	clean, n := filter(raw, allow)
	if clean != raw || n == 0 || n > 16 {
		return false
	}
	media, fingerprints := 0, 0
	for line := range strings.SplitSeq(raw, "\r\n") {
		if strings.ContainsAny(line, "\r\n\x00\t") || strings.TrimSpace(line) != line {
			return false
		}
		switch {
		case strings.HasPrefix(line, "m="):
			if line != "m=application 9 UDP/DTLS/SCTP webrtc-datachannel" {
				return false
			}
			media++
		case strings.HasPrefix(line, "a=fingerprint:"):
			hash, ok := strings.CutPrefix(line, "a=fingerprint:sha-256 ")
			b, err := hex.DecodeString(strings.ReplaceAll(hash, ":", ""))
			if !ok || err != nil || len(b) != 32 || len(hash) != 95 {
				return false
			}
			fingerprints++
		case strings.HasPrefix(line, "a=candidate:"):
			if media != 1 {
				return false
			}
		case strings.Contains(strings.ToLower(line), "candidate") && line != "a=end-of-candidates":
			return false
		}
	}
	return media == 1 && fingerprints == 1
}
