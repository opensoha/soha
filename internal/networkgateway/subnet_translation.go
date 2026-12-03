package networkgateway

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"

	"github.com/opensoha/soha/internal/networkprotocol"
)

var subnetTranslationFakeIP = netip.MustParsePrefix("198.18.0.0/15")

type subnetMappingPair struct{ real, virtual netip.Prefix }

// TranslateAddr1To1 preserves the host bits of addr between two equal-length
// prefixes. It fails closed for invalid pairs or addresses outside fromPrefix.
func TranslateAddr1To1(addr netip.Addr, fromPrefix, toPrefix netip.Prefix) (netip.Addr, bool) {
	if !validTranslationPair(fromPrefix, toPrefix) || !addr.IsValid() || addr.Is4In6() || addr.BitLen() != fromPrefix.Addr().BitLen() || !fromPrefix.Contains(addr) {
		return netip.Addr{}, false
	}
	if addr.Is4() {
		return translateAddr4(addr, fromPrefix, toPrefix), true
	}
	return translateAddr6(addr, fromPrefix, toPrefix), true
}

func validTranslationPair(fromPrefix, toPrefix netip.Prefix) bool {
	return fromPrefix.IsValid() && toPrefix.IsValid() && fromPrefix.Addr().BitLen() == toPrefix.Addr().BitLen() &&
		fromPrefix.Bits() == toPrefix.Bits() && fromPrefix.Bits() > 0 && fromPrefix == fromPrefix.Masked() && toPrefix == toPrefix.Masked() &&
		!fromPrefix.Addr().Is4In6() && !toPrefix.Addr().Is4In6()
}

func translateAddr4(addr netip.Addr, fromPrefix, toPrefix netip.Prefix) netip.Addr {
	from := addr.As4()
	to := toPrefix.Masked().Addr().As4()
	hostMask := ^uint32(0) >> uint32(fromPrefix.Bits()) // #nosec G115 -- bits are bounded to 1..32 by validTranslationPair.
	host := binary.BigEndian.Uint32(from[:]) & hostMask
	var result [4]byte
	binary.BigEndian.PutUint32(result[:], binary.BigEndian.Uint32(to[:])|host)
	return netip.AddrFrom4(result)
}

func translateAddr6(addr netip.Addr, fromPrefix, toPrefix netip.Prefix) netip.Addr {
	from, to := addr.As16(), toPrefix.Masked().Addr().As16()
	mask := hostMask6(fromPrefix.Bits())
	var result [16]byte
	for index := range result {
		result[index] = to[index] | (from[index] & mask[index])
	}
	return netip.AddrFrom16(result)
}

func hostMask6(bits int) [16]byte {
	var mask [16]byte
	for index := range mask {
		offset := index * 8
		switch {
		case offset >= bits:
			mask[index] = 0xff
		case offset+8 <= bits:
			mask[index] = 0
		default:
			mask[index] = byte(0xff >> (bits - offset))
		}
	}
	return mask
}

// ValidateGatewaySubnetMappings enforces 1:1 mapping invariants. When site
// peers are supplied, negotiated mappings must route through one of them and a
// raw CIDR claimed by multiple peers needs exactly one explicit primary.
func ValidateGatewaySubnetMappings(mappings []networkprotocol.WireGuardSubnetMapping, sitePeers map[string][]netip.Prefix) error {
	if len(mappings) > 64 {
		return fmt.Errorf("gateway subnet mappings exceed 64 entries")
	}
	pairs := make([]subnetMappingPair, 0, len(mappings))
	reals := make([]netip.Prefix, 0, len(mappings))
	realCount := make(map[string]int, len(mappings))
	primaryCount := make(map[string]int, len(mappings))
	for _, mapping := range mappings {
		real, virtual, err := gatewayMappingPair(mapping)
		if err != nil {
			return err
		}
		pairs = append(pairs, subnetMappingPair{real: real, virtual: virtual})
		reals = append(reals, real)
		realCount[real.String()]++
		if mapping.PrimaryForRawCIDR {
			primaryCount[real.String()]++
		}
	}
	if err := validateGatewayMappingOverlaps(pairs, reals); err != nil {
		return err
	}
	for real, count := range realCount {
		if count > 1 && len(sitePeers) > 1 && primaryCount[real] != 1 {
			return fmt.Errorf("gateway subnet mapping for %s needs exactly one primary among multiple peers", real)
		}
		if primaryCount[real] > 1 {
			return fmt.Errorf("gateway subnet mapping real CIDR has multiple primaries")
		}
	}
	if len(sitePeers) > 1 {
		for _, current := range pairs {
			if !peerRoutesPrefix(sitePeers, current.virtual) {
				return fmt.Errorf("gateway subnet mapping virtual CIDR is not routed by a site peer")
			}
		}
	}
	return nil
}

func validateGatewayMappingOverlaps(pairs []subnetMappingPair, reals []netip.Prefix) error {
	for index, current := range pairs {
		if current.virtual.Addr().Is4() && current.virtual.Overlaps(subnetTranslationFakeIP) {
			return fmt.Errorf("gateway subnet mapping virtual CIDR overlaps a reserved range")
		}
		for _, real := range reals {
			if current.virtual.Overlaps(real) {
				return fmt.Errorf("gateway subnet mapping virtual CIDR overlaps a real CIDR")
			}
		}
		for _, previous := range pairs[:index] {
			if current.virtual.Overlaps(previous.virtual) {
				return fmt.Errorf("gateway subnet mapping virtual CIDRs overlap")
			}
		}
	}
	return nil
}

func gatewayMappingPair(mapping networkprotocol.WireGuardSubnetMapping) (netip.Prefix, netip.Prefix, error) {
	real, err := canonicalGatewayPrefix(mapping.RealCIDR)
	if err != nil {
		return netip.Prefix{}, netip.Prefix{}, fmt.Errorf("gateway subnet mapping real CIDR: %w", err)
	}
	virtual, err := canonicalGatewayPrefix(mapping.VirtualCIDR)
	if err != nil {
		return netip.Prefix{}, netip.Prefix{}, fmt.Errorf("gateway subnet mapping virtual CIDR: %w", err)
	}
	if real.Addr().BitLen() != virtual.Addr().BitLen() || real.Bits() != virtual.Bits() {
		return netip.Prefix{}, netip.Prefix{}, fmt.Errorf("gateway subnet mapping CIDRs must share address family and prefix length")
	}
	return real, virtual, nil
}

func canonicalGatewayPrefix(raw string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(raw)
	if err != nil || prefix.Addr().Is4In6() || !prefix.Addr().IsGlobalUnicast() || prefix != prefix.Masked() || prefix.Bits() == 0 || prefix.String() != raw {
		return netip.Prefix{}, fmt.Errorf("must be a canonical masked IPv4 or IPv6 prefix")
	}
	return prefix, nil
}

func peerRoutesPrefix(sitePeers map[string][]netip.Prefix, virtual netip.Prefix) bool {
	for _, prefixes := range sitePeers {
		if slices.ContainsFunc(prefixes, func(prefix netip.Prefix) bool { return prefix == virtual }) {
			return true
		}
	}
	return false
}

// SubnetTranslationNftRules returns dnat/snat rules that translate a virtual
// destination to its real site CIDR and the reply source back to virtual,
// preserving host offsets by using equal-length nftables ranges.
func SubnetTranslationNftRules(mappings []networkprotocol.WireGuardSubnetMapping) ([]string, error) {
	if err := ValidateGatewaySubnetMappings(mappings, nil); err != nil {
		return nil, err
	}
	rules := make([]string, 0, len(mappings)*2)
	for _, mapping := range mappings {
		real, virtual, err := gatewayMappingPair(mapping)
		if err != nil {
			return nil, err
		}
		realRange, err := prefixNftRange(real)
		if err != nil {
			return nil, err
		}
		virtualRange, err := prefixNftRange(virtual)
		if err != nil {
			return nil, err
		}
		family := "ip"
		if real.Addr().Is6() {
			family = "ip6"
		}
		rules = append(rules,
			fmt.Sprintf("%s daddr %s dnat %s to %s", family, virtualRange, family, realRange),
			fmt.Sprintf("%s saddr %s snat %s to %s", family, realRange, family, virtualRange),
		)
	}
	return rules, nil
}

func prefixNftRange(prefix netip.Prefix) (string, error) {
	if !prefix.IsValid() || prefix != prefix.Masked() || prefix.Bits() == 0 {
		return "", fmt.Errorf("nft range prefix is invalid")
	}
	if prefix.Addr().Is4() {
		address := prefix.Masked().Addr().As4()
		base := binary.BigEndian.Uint32(address[:])
		last := base | (^uint32(0) >> uint32(prefix.Bits()))                                                                                                                                                        // #nosec G115 -- IPv4 prefix bits are bounded to 1..32 by canonical validation.
		firstAddr, lastAddr := netip.AddrFrom4([4]byte{byte(base >> 24), byte(base >> 16), byte(base >> 8), byte(base)}), netip.AddrFrom4([4]byte{byte(last >> 24), byte(last >> 16), byte(last >> 8), byte(last)}) // #nosec G115 -- extracts the four octets of a masked IPv4 address.
		return nftRangeText(firstAddr, lastAddr), nil
	}
	base := prefix.Masked().Addr().As16()
	mask := hostMask6(prefix.Bits())
	var last [16]byte
	for index := range last {
		last[index] = base[index] | mask[index]
	}
	return nftRangeText(netip.AddrFrom16(base), netip.AddrFrom16(last)), nil
}

func nftRangeText(first, last netip.Addr) string {
	if first == last {
		return first.String()
	}
	return first.String() + "-" + last.String()
}
