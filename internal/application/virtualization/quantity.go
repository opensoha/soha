package virtualization

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

var (
	maxInt64Big = big.NewInt(math.MaxInt64)
	minInt64Big = big.NewInt(math.MinInt64)
)

// parseQuantityBytes parses Kubernetes resource.Quantity strings (binary Ki..Ei,
// decimal m/k/M/G/T/P/E, and scientific notation e/E) into ceiling-rounded int64
// byte values matching k8s.io/apimachinery/pkg/api/resource.Quantity.Value().
func parseQuantityBytes(raw string) (int64, bool) {
	if raw == "" {
		return 0, false
	}
	numPart, suffix, ok := splitQuantitySuffix(raw)
	if !ok || (suffix != "" && strings.ContainsAny(numPart, "eE")) {
		return 0, false
	}
	mantissa, ok := parseDecimalRational(numPart)
	if !ok {
		return 0, false
	}
	scale, ok := quantitySuffixMultiplier(suffix)
	if !ok {
		return 0, false
	}
	product := new(big.Rat).Mul(mantissa, scale)
	return ratCeilingAwayFromZero(product)
}

func splitQuantitySuffix(raw string) (string, string, bool) {
	for _, bin := range []string{"Ki", "Mi", "Gi", "Ti", "Pi", "Ei"} {
		if strings.HasSuffix(raw, bin) {
			return strings.TrimSuffix(raw, bin), bin, true
		}
	}
	last := raw[len(raw)-1]
	switch last {
	case 'n', 'u', 'm', 'k', 'M', 'G', 'T', 'P', 'E':
		// Distinguish scientific notation (e.g. "12E6" has digits after E, whereas
		// suffix 'E' is the final character and preceded by a digit or '.').
		prefix := raw[:len(raw)-1]
		if prefix == "" {
			return "", "", false
		}
		prev := prefix[len(prefix)-1]
		if (prev < '0' || prev > '9') && prev != '.' {
			return "", "", false
		}
		return prefix, string(last), true
	default:
		return raw, "", true
	}
}

func parseDecimalRational(s string) (*big.Rat, bool) {
	if !hasValidQuantityChars(s) {
		return nil, false
	}
	baseStr, expVal, ok := splitScientificExponent(s)
	if !ok || strings.Count(baseStr, ".") > 1 || !hasASCIIZeroToNine(baseStr) {
		return nil, false
	}
	rat, ok := new(big.Rat).SetString(baseStr)
	if !ok {
		return nil, false
	}
	return applyDecimalExponent(rat, expVal), true
}

func hasValidQuantityChars(s string) bool {
	if s == "" || s == "+" || s == "-" || s == "." || s == "+." || s == "-." {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isQuantityMantissaByte(s[i]) {
			return false
		}
	}
	return true
}

func isQuantityMantissaByte(ch byte) bool {
	return (ch >= '0' && ch <= '9') || ch == '+' || ch == '-' || ch == '.' || ch == 'e' || ch == 'E'
}

func splitScientificExponent(s string) (string, int, bool) {
	expIdx := strings.IndexAny(s, "eE")
	if expIdx < 0 {
		return s, 0, true
	}
	baseStr := s[:expIdx]
	expPart := s[expIdx+1:]
	if baseStr == "" || expPart == "" || strings.ContainsAny(expPart, ".eE") {
		return "", 0, false
	}
	parsedExp, err := strconv.Atoi(expPart)
	if err != nil || parsedExp < -100 || parsedExp > 100 {
		return "", 0, false
	}
	return baseStr, parsedExp, true
}

func applyDecimalExponent(rat *big.Rat, expVal int) *big.Rat {
	if expVal == 0 {
		return rat
	}
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(absInt(expVal))), nil)
	if expVal > 0 {
		return rat.Mul(rat, new(big.Rat).SetInt(pow))
	}
	return rat.Quo(rat, new(big.Rat).SetInt(pow))
}

func hasASCIIZeroToNine(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			return true
		}
	}
	return false
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func quantitySuffixMultiplier(suffix string) (*big.Rat, bool) {
	switch suffix {
	case "":
		return big.NewRat(1, 1), true
	case "n":
		return big.NewRat(1, 1_000_000_000), true
	case "u":
		return big.NewRat(1, 1_000_000), true
	case "m":
		return big.NewRat(1, 1000), true
	case "k":
		return big.NewRat(1_000, 1), true
	case "M":
		return big.NewRat(1_000_000, 1), true
	case "G":
		return big.NewRat(1_000_000_000, 1), true
	case "T":
		return big.NewRat(1_000_000_000_000, 1), true
	case "P":
		return big.NewRat(1_000_000_000_000_000, 1), true
	case "E":
		return big.NewRat(1_000_000_000_000_000_000, 1), true
	case "Ki":
		return big.NewRat(1<<10, 1), true
	case "Mi":
		return big.NewRat(1<<20, 1), true
	case "Gi":
		return big.NewRat(1<<30, 1), true
	case "Ti":
		return big.NewRat(1<<40, 1), true
	case "Pi":
		return big.NewRat(1<<50, 1), true
	case "Ei":
		return big.NewRat(1<<60, 1), true
	default:
		return nil, false
	}
}

func ratCeilingAwayFromZero(r *big.Rat) (int64, bool) {
	num := r.Num()
	den := r.Denom()
	quo, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	if rem.Sign() > 0 {
		quo.Add(quo, big.NewInt(1))
	} else if rem.Sign() < 0 {
		quo.Sub(quo, big.NewInt(1))
	}
	if quo.Cmp(maxInt64Big) > 0 || quo.Cmp(minInt64Big) < 0 {
		return 0, false
	}
	return quo.Int64(), true
}
