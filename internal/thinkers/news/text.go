package news

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// number writes a number as the page writes it, with the thousands grouped: "1,092", "0.5".
func number[N int | float64](n N) string {
	return textutil.ThousandsNumber(float64(n))
}

// count names a number of things: "1 commit", "1,092 commits".
func count[N int | float64](n N, noun string) string {
	return countOf(n, noun, noun+"s")
}

// countOf is count for a noun whose plural is not its singular with an "s".
func countOf[N int | float64](n N, singular, plural string) string {
	if n == 1 {
		return number(n) + " " + singular
	}
	return number(n) + " " + plural
}

// inDays divides once: two divisions can end on another last digit, and the result is rounded.
func inDays(length time.Duration) float64 { return length.Seconds() / 86400 }

// span names a length of time: "1.4 days", "30 days", with one decimal place below ten days.
func span(length time.Duration) string {
	days := inDays(length)
	if days >= 10 {
		return count(math.RoundToEven(days), "day")
	}
	return count(textutil.Round(days, 1), "day")
}

// listing names up to limit things: "a", "a and b", "a, b and c", "a, b, c and 4 more".
func listing(names []string, limit int) string {
	if len(names) > limit {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
	}
	return textutil.Listing(names)
}

// agree returns a unit as it agrees with its number: the base of a share ("1 of 17 changes"), else the value ("1
// change"). Every unit is a plural that ends in "s".
func agree(plural string, value *float64, of *int) string {
	single := value != nil && *value == 1
	if of != nil {
		single = *of == 1
	}
	if single {
		return strings.TrimSuffix(plural, "s")
	}
	return plural
}
