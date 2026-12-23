package evidence

import (
	"strings"
	"unicode"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// Quantity is a number of a text with its unit.
type Quantity struct {
	Start, End int    // in characters. Start is that of the sign or the currency, End is behind the letters of the unit
	Value      string // without the commas of thousands, with a sign that stands directly before the quantity
	Unit       string // one name per unit, "" for none
}

var (
	// A number with what stands around it: a currency before it ("USD 42", "$42") and the letters directly behind it
	// ("42ms", "120Mbps", "37x"). Not the digits inside an id or a name: "v2", "n_12ab" (docs/adr/0222). The digits
	// may be grouped by thousands: "1,200" is one number. A sign directly before the quantity belongs to it
	// ("-$1,200", "-0.12"). The hyphen of a range or a date is no sign ("10-12").
	numberPattern = compile(`(?<![\w.])([-+\u2212])?(?:(USD|EUR|GBP|CHF)[ \u00a0]?|([$\u20ac\u00a3])[ \u00a0]?)?` +
		`(\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?)([A-Za-z]+)?(?!\w)`)
	shortHash = compile(`^[0-9a-f]{7,40}\z`) // Git writes a hash in lower case: "500000B" is bytes, not a hash
	unitWord  = compile(`\G(?:[ \u00a0]?(%)|[ \u00a0]([A-Za-z]+)(?![\w-]))`)
	timesWord = compile(`\G[ \u00a0]times\b((?:[ \u00a0]+[A-Za-z']+){0,3})`, ignoreCase)
)

var currencies = map[string]string{
	"USD": "USD", "EUR": "EUR", "GBP": "GBP", "CHF": "CHF", "$": "USD", "\u20ac": "EUR", "\u00a3": "GBP",
}

// units of measure, in the spellings a text uses, with one name each. A unit may also stand after a blank. Time,
// percent and money are read in any case.
var units = map[string]string{
	"ms": "ms", "msec": "ms", "millisecond": "ms", "milliseconds": "ms",
	"s": "s", "sec": "s", "secs": "s", "second": "s", "seconds": "s",
	"min": "min", "mins": "min", "minute": "min", "minutes": "min",
	"h": "h", "hr": "h", "hrs": "h", "hour": "h", "hours": "h",
	"d": "d", "day": "d", "days": "d", "week": "w", "weeks": "w", "month": "mo", "months": "mo",
	"year": "y", "years": "y", "percent": "%", "pct": "%",
	"usd": "USD", "dollar": "USD", "dollars": "USD", "eur": "EUR", "euro": "EUR", "euros": "EUR",
	"cent": "cent", "cents": "cent",
	"byte": "B", "bytes": "B", "kilobyte": "kB", "kilobytes": "kB", "megabyte": "MB", "megabytes": "MB",
	"gigabyte": "GB", "gigabytes": "GB", "terabyte": "TB", "terabytes": "TB",
	"bit": "bit", "bits": "bit", "kilobit": "kbit", "kilobits": "kbit", "megabit": "Mbit", "megabits": "Mbit",
	"gigabit": "Gbit", "gigabits": "Gbit",
}

// sizes keep their case: "MB" is megabytes and "Mb" is megabits, eight times less. A spelling that is neither ("mb")
// stays as it is written and matches only itself.
var sizes = map[string]string{
	"B": "B", "kB": "kB", "KB": "kB", "MB": "MB", "GB": "GB", "TB": "TB", "kb": "kbit", "Kb": "kbit", "Mb": "Mbit", "Gb": "Gbit",
}

// Quantities returns every number of a text with its unit.
//
// The unit is what stands directly behind the digits ("42ms", "120Mbps", "37x"), or a unit of measure after a blank
// ("42 milliseconds", "5 percent"), or a currency before the number ("USD 42", "$42"). Units of measure get one name,
// so "42 ms" and "42ms" are the same and "42 seconds" is another. A word that is no unit of measure ("23 commits") is
// no unit. A commit hash that starts with digits is no number.
func Quantities(text string) []Quantity {
	return quantities([]rune(text))
}

func quantities(text []rune) []Quantity {
	var found []Quantity
	for _, m := range numberPattern.all(text) {
		digits, attached := m.group(4), m.group(5)
		if attached != "" && unitName(attached) == "" && shortHash.matches(digits+attached) {
			continue // "1234abc" is a hash, and CheckReferences checks hashes
		}
		value := strings.ReplaceAll(digits, ",", "")
		switch m.group(1) {
		case "+":
			value = "+" + value
		case "-", "\u2212":
			value = "-" + value
		}
		unit := unitBehind(text, m.end(), attached)
		// a currency before the number and a scale behind it belong together: "$42k" is not "42k" in euros
		switch money := currencies[m.group(2)+m.group(3)]; {
		case money == "":
		case unit == "":
			unit = money
		case unit != money:
			unit = money + " " + unit
		}
		found = append(found, Quantity{Start: m.start(), End: m.end(), Value: value, Unit: unit})
	}
	return found
}

// unitName returns the one name of a unit of measure, or "" when the word is none.
func unitName(word string) string {
	if size := sizes[word]; size != "" {
		return size
	}
	return units[strings.ToLower(word)]
}

// attachedUnit names the letters directly behind the digits. They are a unit in any case, by their own spelling
// ("37x"), unless they make an ordinal: "22nd" and "99.4th" are the numbers 22 and 99.4.
func attachedUnit(letters string) string {
	if size := sizes[letters]; size != "" {
		return size
	}
	switch strings.ToLower(letters) {
	case "st", "nd", "rd", "th":
		return ""
	}
	if unit := unitName(letters); unit != "" {
		return unit
	}
	return letters
}

func unitBehind(text []rune, end int, attached string) string {
	if unit := attachedUnit(attached); unit != "" {
		return unit
	}
	if end < len(text) && text[end] == '\u00d7' {
		return "x"
	}
	if unit, found := timesUnit(text, end); found {
		return unit
	}
	word, found := unitWord.find(text, end)
	switch {
	case !found:
		return ""
	case word.has(1):
		return "%"
	}
	return unitName(word.group(2))
}

// "N times" is a multiplier ("44.9 times the median", "22 times as many") only before one of these words. Before the
// end of a clause or a word of frequency ("22 times a day", "22 times, at t0") it is a count without a unit. Before any
// other word it is "times", which only the same wording vouches for (docs/adr/0245).
var (
	comparing = textutil.WordSet(`the as more larger bigger higher greater smaller lower less fewer faster slower longer shorter
		that what its their a an`)
	frequency = textutil.WordSet(`per each every in at on over during since before after across within between by and or from to for
		so until while when out of`)
	adverbs   = textutil.WordSet("altogether overall already now today since so total again too alone together then there here still yet ago")
	asCompare = textutil.WordSet(`many much often large big high long fast slow few little frequently likely complex deep wide old
		costly expensive heavy`)
	pointing = textutil.WordSet("previous last next same following first whole entire single preceding prior")
	// words of a period: "22 times the previous day" counts, "22 times the median" compares
	periods = textutil.WordSet(`day days week weeks month months year years hour hours minute minutes quarter quarters night
		morning evening sprint release run build deploy time`)
)

// timesUnit returns the unit of "N times" behind the digits: "x" before a comparison ("the median", "as many", "a
// typical module"), "" for a count (the end of a clause, a word of frequency, or a period within the next words: "a
// day", "the previous day"), else "times".
func timesUnit(text []rune, end int) (unit string, found bool) {
	m, found := timesWord.find(text, end)
	if !found {
		return "", false
	}
	words := strings.FieldsFunc(strings.ToLower(m.group(1)), unicode.IsSpace)
	for i := range words {
		words[i] = strings.TrimSuffix(words[i], "'s")
	}
	first, second, third := at(words, 0), at(words, 1), at(words, 2)
	switch {
	case first == "" || frequency[first]:
		return "", true
	case first == "as" && !asCompare[second] && third != "as":
		return "", true // "22 times as the queue grew": "as" starts a clause of time
	case comparing[first]:
		if periods[second] || pointing[second] && periods[third] {
			return "", true
		}
		return "x", true
	case strings.HasSuffix(first, "ly") || adverbs[first]:
		return "", true // "changed 29 times recently"
	}
	return "times", true
}
