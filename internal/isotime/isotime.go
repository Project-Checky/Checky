// Package isotime reads and writes the ISO 8601 times of notes, caches and logs, and names days, months and
// quarters. Everything is in UTC.
package isotime

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	secondLayout = "2006-01-02T15:04:05Z"
	dayLayout    = "2006-01-02"
	monthLayout  = "2006-01"
)

// Format writes t in UTC to the second: "2026-11-28T17:12:02Z". A fraction of a second is cut.
func Format(t time.Time) string {
	return t.UTC().Format(secondLayout)
}

// FormatExact is Format, but keeps a fraction of a second as microseconds when t has one.
func FormatExact(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format(secondLayout)
	}
	return t.Format("2006-01-02T15:04:05.000000Z")
}

// FromUnix writes a Unix time in seconds like Format.
func FromUnix(seconds int64) string {
	return Format(time.Unix(seconds, 0))
}

// Day writes the UTC day of t: "2026-11-28".
func Day(t time.Time) string {
	return t.UTC().Format(dayLayout)
}

// DayName writes the UTC day of t as a sentence names it: "26 Nov 2026".
func DayName(t time.Time) string {
	return t.UTC().Format("2 Jan 2006")
}

// WeekdayName is DayName with the day of the week in front: "Thursday 26 Nov 2026".
func WeekdayName(t time.Time) string {
	return t.UTC().Format("Monday 2 Jan 2006")
}

// Month writes the UTC month of t: "2026-11".
func Month(t time.Time) string {
	return t.UTC().Format(monthLayout)
}

// Quarter writes the UTC calendar quarter of t: "2026-Q4".
func Quarter(t time.Time) string {
	t = t.UTC()
	return fmt.Sprintf("%d-Q%d", t.Year(), quarterIndex(t)+1)
}

// QuarterStart returns the first moment of the UTC calendar quarter of t.
func QuarterStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), time.Month(3*quarterIndex(t)+1), 1, 0, 0, 0, 0, time.UTC)
}

// NextQuarter returns the first moment of the quarter behind that of t.
func NextQuarter(t time.Time) time.Time {
	return QuarterStart(t).AddDate(0, 3, 0)
}

func quarterIndex(t time.Time) int {
	return (int(t.Month()) - 1) / 3
}

// DayStart returns the first moment of the UTC day of t.
func DayStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// ParseEnd reads a time that ends a span: a day without a time includes the whole of that day, to the microsecond.
func ParseEnd(text string) (time.Time, error) {
	t, err := Parse(text)
	if err != nil || len(text) != len(dayLayout) {
		return t, err
	}
	return DayStart(t).AddDate(0, 0, 1).Add(-time.Microsecond), nil
}

var errFormat = errors.New("not an ISO 8601 time")

// Parse reads an ISO 8601 date or date and time and returns it in UTC. A time without an offset is UTC. The
// extended and the basic form are read ("2026-11-28", "20261128T1712"), also a week date ("2026-W48-6"), any
// single character between date and time, and a fraction of a second, which is cut to microseconds.
func Parse(text string) (time.Time, error) {
	t, err := parse(text)
	if err != nil {
		return time.Time{}, fmt.Errorf("time %q: %w", text, err)
	}
	return t, nil
}

func parse(text string) (time.Time, error) {
	day, rest, err := parseDate(text)
	if err != nil {
		return time.Time{}, err
	}
	if rest == "" {
		return day, nil
	}
	_, separator := utf8.DecodeRuneInString(rest)
	clock, offset, err := parseClock(rest[separator:])
	if err != nil {
		return time.Time{}, err
	}
	return day.Add(clock - offset), nil
}

// parseDate reads the date in front of text and returns what follows it.
func parseDate(text string) (day time.Time, rest string, err error) {
	if len(text) < 7 {
		return day, "", errFormat
	}
	year, err := digits(text[:4])
	if err != nil {
		return day, "", err
	}
	extended := text[4] == '-'
	rest = text[4:]
	if extended {
		rest = rest[1:]
	}
	if strings.HasPrefix(rest, "W") {
		return parseWeekDate(year, rest[1:], extended)
	}
	month, rest, err := pair(rest)
	if err != nil {
		return day, "", err
	}
	if extended {
		var found bool
		if rest, found = strings.CutPrefix(rest, "-"); !found {
			return day, "", errFormat
		}
	}
	dayOfMonth, rest, err := pair(rest)
	if err != nil {
		return day, "", err
	}
	day = time.Date(year, time.Month(month), dayOfMonth, 0, 0, 0, 0, time.UTC)
	if year < 1 || int(day.Month()) != month || day.Day() != dayOfMonth { // time.Date turns the 30th of February into March
		return day, "", errors.New("no such day")
	}
	return day, rest, nil
}

func parseWeekDate(year int, text string, extended bool) (day time.Time, rest string, err error) {
	week, rest, err := pair(text)
	if err != nil {
		return day, "", err
	}
	weekday := 1
	switch {
	case extended && strings.HasPrefix(rest, "-"):
		if len(rest) < 2 {
			return day, "", errFormat
		}
		weekday, err = digits(rest[1:2])
		rest = rest[2:]
	case !extended && rest != "" && rest[0] >= '0' && rest[0] <= '9':
		weekday, err = digits(rest[:1])
		rest = rest[1:]
	}
	if err != nil {
		return day, "", err
	}
	// the 4th of January is always in week 1
	fourth := time.Date(year, time.January, 4, 0, 0, 0, 0, time.UTC)
	monday := fourth.AddDate(0, 0, -(int(fourth.Weekday())+6)%7)
	day = monday.AddDate(0, 0, 7*(week-1)+weekday-1)
	if isoYear, isoWeek := day.ISOWeek(); weekday < 1 || weekday > 7 || isoYear != year || isoWeek != week {
		return day, "", errors.New("no such week or day of the week")
	}
	return day, rest, nil
}

// parseClock reads "17:12:02.5+01:00": the time since the start of the day, and the offset from UTC.
func parseClock(text string) (clock, offset time.Duration, err error) {
	local, zone, sign := text, "", 0
	if i := strings.IndexAny(text, "Z+-"); i >= 0 {
		// git writes a blank in front of the offset: "17:12:02 +0100"
		local, zone = strings.TrimSuffix(text[:i], " "), text[i+1:]
		switch text[i] {
		case 'Z':
			if zone != "" {
				return 0, 0, errFormat
			}
		case '+':
			sign = 1
		case '-':
			sign = -1
		}
	}
	if clock, err = parseTime(local); err != nil {
		return 0, 0, err
	}
	if clock >= 24*time.Hour {
		return 0, 0, errors.New("the hour is above 23")
	}
	if sign == 0 {
		return clock, 0, nil
	}
	if offset, err = parseTime(zone); err != nil {
		return 0, 0, err
	}
	if offset >= 24*time.Hour {
		return 0, 0, errors.New("the offset is a day or more")
	}
	return clock, time.Duration(sign) * offset, nil
}

// parseTime reads HH, HH:MM, HH:MM:SS with a fraction, or the same without colons.
func parseTime(text string) (time.Duration, error) {
	main, fraction, hasFraction := text, "", false
	if i := strings.IndexAny(text, ".,"); i >= 0 {
		main, fraction, hasFraction = text[:i], text[i+1:], true
	}
	extended := len(main) > 2 && main[2] == ':'
	var parts [3]int
	n := 0
	for rest := main; n == 0 || rest != ""; n++ {
		if n == len(parts) {
			return 0, errFormat
		}
		if n > 0 && extended {
			var found bool
			if rest, found = strings.CutPrefix(rest, ":"); !found {
				return 0, errFormat
			}
		}
		var err error
		if parts[n], rest, err = pair(rest); err != nil {
			return 0, err
		}
	}
	if parts[1] > 59 || parts[2] > 59 {
		return 0, errors.New("minutes or seconds above 59")
	}
	clock := time.Duration(parts[0])*time.Hour + time.Duration(parts[1])*time.Minute + time.Duration(parts[2])*time.Second
	if !hasFraction {
		return clock, nil
	}
	if n < len(parts) || fraction == "" {
		return 0, errFormat
	}
	if _, err := digits(fraction[:min(len(fraction), 6)]); err != nil {
		return 0, err
	}
	for _, c := range fraction {
		if c < '0' || c > '9' {
			return 0, errFormat
		}
	}
	micros, err := digits((fraction + "00000")[:6])
	return clock + time.Duration(micros)*time.Microsecond, err
}

// pair reads two digits in front of text.
func pair(text string) (value int, rest string, err error) {
	if len(text) < 2 {
		return 0, "", errFormat
	}
	value, err = digits(text[:2])
	return value, text[2:], err
}

func digits(text string) (int, error) {
	for _, c := range text {
		if c < '0' || c > '9' {
			return 0, errFormat
		}
	}
	value, err := strconv.Atoi(text)
	if err != nil {
		return 0, errFormat
	}
	return value, nil
}
