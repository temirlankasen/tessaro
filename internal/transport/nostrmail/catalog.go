package nostrmail

import "slices"

// CatalogCodes indexes the immutable host catalog carried by the release.
// A new hostname requires a reviewed binary. A peer may select only codes.
const CatalogCodes = "1234"
const fourthOperator = "relay.nostrcheck.me"

func allowedOperator(host string) bool {
	return host == fourthOperator || slices.Contains(operators[:], host)
}

// ValidOperators permits only canonical, duplicate-free sets with redundant delivery.
func ValidOperators(codes string) bool {
	if len(codes) < 2 || len(codes) > len(CatalogCodes) {
		return false
	}
	for i := range len(codes) {
		if codes[i] < '1' || codes[i] > '4' || i > 0 && codes[i-1] >= codes[i] {
			return false
		}
	}
	return true
}
func selected(codes string) []string {
	if codes == "" {
		return operators[:]
	}
	if !ValidOperators(codes) {
		return nil
	}
	hosts := make([]string, 0, len(codes))
	for _, code := range codes {
		if code == '4' {
			hosts = append(hosts, fourthOperator)
		} else {
			hosts = append(hosts, operators[code-'1'])
		}
	}
	return hosts
}
