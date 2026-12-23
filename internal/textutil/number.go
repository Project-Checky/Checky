package textutil

import (
	"math"
	"strconv"
	"strings"
)

// Round rounds x to digits decimal places. The exact binary value decides, and an exact tie goes to the even
// digit: 2.675 is a little below the tie and gives 2.67, 0.125 gives 0.12.
func Round(x float64, digits int) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	// strconv rounds the exact decimal value half to even, a product with a power of ten would not
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(x, 'f', digits, 64), 64)
	if err != nil {
		return x
	}
	return rounded
}

// RoundInt rounds x to a whole number, half to even: 0.5 gives 0 and 1.5 gives 2.
func RoundInt(x float64) int {
	return int(math.RoundToEven(x))
}

// Sum adds floats with compensated summation, so ten times 0.1 is exactly 1.
func Sum(values []float64) float64 {
	var sum, lost float64
	for _, x := range values {
		next := sum + x
		if math.Abs(sum) >= math.Abs(x) {
			lost += (sum - next) + x
		} else {
			lost += (x - next) + sum
		}
		sum = next
	}
	if lost != 0 && !math.IsInf(lost, 0) && !math.IsNaN(lost) {
		return sum + lost
	}
	return sum
}

// Float writes x the way a text shows a measured value: the shortest digits that name it, always with a decimal
// point or an exponent. 3 is "3.0", and the exponent starts below 1e-4 and at 1e16 ("1e-05", "1e+16").
func Float(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	case x != 0 && (math.Abs(x) < 1e-4 || math.Abs(x) >= 1e16):
		return strconv.FormatFloat(x, 'e', -1, 64)
	}
	text := strconv.FormatFloat(x, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

// Number writes x without the ".0" of a whole number: "3", "0.5".
func Number(x float64) string {
	if x == math.Trunc(x) && math.Abs(x) < 1<<63 {
		return strconv.FormatInt(int64(x), 10)
	}
	return Float(x)
}

// Short6 writes x with at most six significant digits and without trailing zeros: 27.5, 1e+06.
func Short6(x float64) string {
	if x == 0 {
		if math.Signbit(x) {
			return "-0"
		}
		return "0"
	}
	// the rounded value decides between the plain form and the exponent, so 999999.5 is 1e+06
	scientific := strconv.FormatFloat(x, 'e', 5, 64)
	mantissa, exponent, _ := strings.Cut(scientific, "e")
	power, err := strconv.Atoi(exponent)
	if err != nil {
		return scientific // NaN and the infinities have no exponent
	}
	if power < -4 || power >= 6 {
		return trimZeros(mantissa) + "e" + exponent
	}
	return trimZeros(strconv.FormatFloat(x, 'f', 5-power, 64))
}

func trimZeros(text string) string {
	if !strings.Contains(text, ".") {
		return text
	}
	return strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
}

// Fixed writes x with exactly digits decimal places.
func Fixed(x float64, digits int) string {
	return strconv.FormatFloat(x, 'f', digits, 64)
}

// Percent writes the share x as a percentage with digits decimal places, without the sign: 0.5 gives "50".
func Percent(x float64, digits int) string {
	return Fixed(x*100, digits)
}

// Thousands writes n with the thousands grouped: "1,092".
func Thousands(n int) string {
	text := strconv.Itoa(n)
	sign := ""
	if n < 0 {
		sign, text = "-", text[1:]
	}
	var b strings.Builder
	b.WriteString(sign)
	for i, digit := range text {
		if i > 0 && (len(text)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(digit)
	}
	return b.String()
}

// ThousandsNumber is Number with the thousands grouped: "1,092", "1,092.5".
func ThousandsNumber(x float64) string {
	text := Number(x)
	whole, fraction, found := strings.Cut(text, ".")
	n, err := strconv.Atoi(whole)
	if err != nil {
		return text // an exponent
	}
	grouped := Thousands(n)
	if n == 0 && math.Signbit(x) && x != 0 {
		grouped = "-0"
	}
	if found {
		grouped += "." + fraction
	}
	return grouped
}

// Count names a number of things: "1 commit", "5 commits". The plural is the noun with an "s".
func Count(n int, noun string) string {
	return CountOf(n, noun, noun+"s")
}

// CountOf is Count for a noun whose plural is not its singular with an "s".
func CountOf(n int, singular, plural string) string {
	return strconv.Itoa(n) + " " + Plural(n, singular, plural)
}

// Plural picks the form that agrees with n.
func Plural(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}
