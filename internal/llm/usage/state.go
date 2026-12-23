package usage

import (
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/textutil"
)

func reservedCost(open []Reservation, provider string) float64 {
	return sumFor(open, provider, func(r Reservation) (string, float64) { return r.Provider, r.CostUSD })
}

func loggedCost(entries []Entry, provider string) float64 {
	return sumFor(entries, provider, func(e Entry) (string, float64) { return e.Provider, e.CostUSD })
}

func sumFor[T any](items []T, provider string, cost func(T) (string, float64)) float64 {
	var costs []float64
	for _, item := range items {
		if of, usd := cost(item); of == provider {
			costs = append(costs, usd)
		}
	}
	return textutil.Sum(costs)
}

// State is what is spent of one budget, as the export and the status file show it.
type State struct {
	BudgetUSD     float64  `json:"budget_usd"`
	LimitUSD      float64  `json:"limit_usd"`
	PerDayUSD     *float64 `json:"per_day_usd"`
	SpentUSD      float64  `json:"spent_usd"`
	SpentTodayUSD float64  `json:"spent_today_usd"`
}

// States returns the state per provider. One usage log serves every board of a machine, so this is not the spending
// for one repository.
func (l *Log) States() (map[string]State, error) {
	entries, err := l.Entries()
	if err != nil {
		return nil, err
	}
	open, err := l.OpenBeside(entries)
	if err != nil {
		return nil, err
	}
	states := map[string]State{}
	for _, provider := range llm.Providers() {
		state := State{
			BudgetUSD: l.Budget(provider), LimitUSD: textutil.Round(l.Limit(provider), 6),
			SpentUSD:      textutil.Round(loggedCost(entries, provider)+reservedCost(open, provider), 6),
			SpentTodayUSD: textutil.Round(l.today(provider, entries, open), 6),
		}
		if perDay, ok := l.PerDay(provider); ok {
			state.PerDayUSD = &perDay
		}
		states[provider] = state
	}
	return states, nil
}

// Spent returns the logged cost of a provider plus its open reservations.
func (l *Log) Spent(provider string) (float64, error) {
	entries, err := l.Entries()
	if err != nil {
		return 0, err
	}
	open, err := l.OpenBeside(entries)
	return loggedCost(entries, provider) + reservedCost(open, provider), err
}

// SpentToday returns the logged cost of the current UTC day plus every open reservation.
func (l *Log) SpentToday(provider string) (float64, error) {
	entries, err := l.Entries()
	if err != nil {
		return 0, err
	}
	open, err := l.OpenBeside(entries)
	return l.today(provider, entries, open), err
}

func (l *Log) today(provider string, entries []Entry, open []Reservation) float64 {
	day := isotime.Day(l.now())
	earlier := func(e Entry) bool { return !strings.HasPrefix(e.Timestamp, day) }
	return loggedCost(slices.DeleteFunc(slices.Clone(entries), earlier), provider) + reservedCost(open, provider)
}
