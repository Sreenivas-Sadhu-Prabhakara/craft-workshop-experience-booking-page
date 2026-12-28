// Package workshop is the logic of a craft studio's booking book: what a place
// costs, who holds one, what has been paid, and what still needs doing. It is
// pure: no files, no network, and the clock is always passed in.
package workshop

import (
	"fmt"
	"strconv"
	"strings"
)

// Money is always an integer count of minor units: paise in India, centavos in
// the Philippines. Nothing in this package does money arithmetic in floating
// point. Where a division is unavoidable (a pack split between guests, a tax
// share) the result is rounded UP to the next paisa or centavo when it is a
// cost, so a cost is never understated.

// Market decides the currency, the dialling code and how a deposit is asked for.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// maxAmount caps one amount at 10,000,000.00, so sums stay far inside int64.
const maxAmount int64 = 1_000_000_000

// parseScaled reads a plain decimal such as "1.5" as an integer count of
// 10^-places. Extra decimals are refused, never rounded away.
func parseScaled(what, s string, places int) (int64, error) {
	raw := strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	whole, frac, dot := strings.Cut(raw, ".")
	if raw == "" || (dot && frac == "") {
		return 0, fmt.Errorf("%s: type a number", what)
	}
	if whole == "" {
		whole = "0"
	}
	if len(frac) > places {
		return 0, fmt.Errorf("%s: %q has more than %d decimal places", what, s, places)
	}
	digits := whole + frac + strings.Repeat("0", places-len(frac))
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%s: %q is not a plain number", what, s)
		}
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n > maxAmount {
		return 0, fmt.Errorf("%s: %q is too large", what, s)
	}
	return n, nil
}

// parseMoney reads an amount typed as "450", "450.5" or "1,20,000.50". An empty
// box is nought only where the caller says so.
func parseMoney(what, s string, emptyIsZero bool) (int64, error) {
	if emptyIsZero && strings.TrimSpace(s) == "" {
		return 0, nil
	}
	return parseScaled(what, s, 2)
}

// decimal renders minor units as "245.00", the form a UPI link carries.
func decimal(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/100, minor%100)
}

// Format renders minor units for people, with Indian or Western grouping.
func (m Market) Format(minor int64) string {
	sign, symbol, first, rest := "", "₹", 3, 2
	if m == Philippines {
		symbol, rest = "₱", 3
	}
	if minor < 0 {
		sign, minor = "-", -minor
	}
	whole := strconv.FormatInt(minor/100, 10)
	for i, step := len(whole)-first, rest; i > 0; i -= step {
		whole = whole[:i] + "," + whole[i:]
	}
	if minor%100 == 0 {
		return sign + symbol + whole
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, symbol, whole, minor%100)
}

// ceilDiv divides non-negative a by positive b, rounding up.
func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }
