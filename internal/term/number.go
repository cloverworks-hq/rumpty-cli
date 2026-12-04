package term

import (
	"math"
	"strconv"
	"strings"
)

// Thousands formats a whole number with comma separators, e.g. 1,000,000.
func Thousands(n int64) string {
	return group(strconv.FormatInt(n, 10))
}

// Decimal formats v with the given number of decimals and comma separators,
// e.g. Decimal(59670, 2) is "59,670.00".
func Decimal(v float64, places int) string {
	s := strconv.FormatFloat(v, 'f', places, 64)
	intPart, frac, hasFrac := strings.Cut(s, ".")
	out := group(intPart)
	if hasFrac {
		out += "." + frac
	}
	return out
}

// Amount formats a money value in major units, such as "NGN 59,670.00".
// It keeps two decimals for 1 and above and four decimals below 1, so a
// small rate like 0.0140 is not rounded away.
func Amount(currency string, v float64) string {
	places := 2
	if v != 0 && math.Abs(v) < 1 {
		places = 4
	}
	return currency + " " + Decimal(v, places)
}

// group inserts commas into a string of digits that may start with "-".
func group(digits string) string {
	sign := ""
	if strings.HasPrefix(digits, "-") {
		sign, digits = "-", digits[1:]
	}
	n := len(digits)
	if n <= 3 {
		return sign + digits
	}
	var b strings.Builder
	b.WriteString(sign)
	head := n % 3
	if head > 0 {
		b.WriteString(digits[:head])
	}
	for i := head; i < n; i += 3 {
		if b.Len() > len(sign) {
			b.WriteByte(',')
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}
