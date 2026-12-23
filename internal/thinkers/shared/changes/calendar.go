package changes

import (
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
)

// MonthsBefore returns the same day and time that many calendar months earlier, or the last day of a shorter month.
func MonthsBefore(t time.Time, months int) time.Time {
	t = t.UTC()
	hour, minute, second := t.Clock()
	first := time.Date(t.Year(), t.Month()-time.Month(months), 1, hour, minute, second, t.Nanosecond(), time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(t.Day(), last)-1)
}

// Months returns every month from the one of first to the one of last, both included: "2023-01" to "2026-11".
func Months(first, last time.Time) []string {
	first = first.UTC()
	end := isotime.Month(last)
	var months []string
	for t := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC); isotime.Month(t) <= end; t = t.AddDate(0, 1, 0) {
		months = append(months, isotime.Month(t))
	}
	return months
}
