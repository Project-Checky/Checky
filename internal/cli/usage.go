package cli

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/models"
	"github.com/Project-Checky/Checky/internal/llm/usage"
	"github.com/Project-Checky/Checky/internal/textutil"
)

func (a *app) usageCommand() *cobra.Command {
	var path string
	cmd := newCommand("usage", "Totals of the model calls per provider, model and purpose, and what is left until the limits.", nil,
		func(context.Context, []string) error {
			limits, err := usage.LimitsFromEnv(os.Getenv)
			if err != nil {
				return err
			}
			log := usage.New(cmp.Or(path, usage.Path(os.Getenv, a.dirs.Data)), limits)
			report, err := usageReport(log)
			if err != nil {
				return err
			}
			next, err := nextModels(filepath.Join(a.dirs.Config, "models.yaml"))
			if err != nil {
				return err
			}
			return a.out.line(strings.Join(append(report, next...), "\n"))
		})
	cmd.Flags().StringVar(&path, "log", "", "Usage log. Default: CHECKY_USAGE_LOG, else <data dir>/llm-usage.jsonl")
	return cmd
}

// spending adds up entries of the usage log.
type spending struct {
	calls, in, out int
	costs          []float64
}

func (s *spending) add(e usage.Entry) {
	s.calls++
	s.in += e.InputTokens
	s.out += e.OutputTokens
	s.costs = append(s.costs, e.CostUSD)
}

func (s *spending) cost() float64 { return textutil.Sum(s.costs) }

// usageReport returns one block per provider, then one row per provider, model and purpose. A call is one request that
// was sent once. A request that the gateway sent again is a call of its own.
func usageReport(log *usage.Log) ([]string, error) {
	entries, err := log.Entries()
	if err != nil {
		return nil, err
	}
	open, err := log.OpenBeside(entries)
	if err != nil {
		return nil, err
	}
	lines := []string{"usage log " + log.Path()}
	for _, provider := range llm.Providers() {
		block, err := providerReport(log, provider, entries, open)
		if err != nil {
			return nil, err
		}
		lines = append(lines, block...)
	}
	return append(lines, usageTable(entries)...), nil
}

func providerReport(log *usage.Log, provider string, entries []usage.Entry, open []usage.Reservation) ([]string, error) {
	var all, worst spending
	var reservations []float64
	free := 0
	for _, e := range entries {
		if e.Provider != provider {
			continue
		}
		all.add(e)
		if e.CostUSD == 0 {
			free++
		} else if e.WorstCase() {
			worst.add(e)
		}
	}
	for _, r := range open {
		if r.Provider == provider {
			reservations = append(reservations, r.CostUSD)
		}
	}
	reserved, limit := textutil.Sum(reservations), log.Limit(provider)
	lines := []string{fmt.Sprintf("%s: %d calls, tokens in %d out %d, cost %.6f USD", provider, all.calls, all.in, all.out, all.cost())}
	if worst.calls > 0 {
		lines = append(lines, fmt.Sprintf("  %d calls without an answer or without readable usage count with their worst case: %.6f USD", worst.calls, worst.cost()))
	}
	if free > 0 {
		lines = append(lines, fmt.Sprintf("  %d calls were not billed (error answer or no connection)", free))
	}
	lines = append(lines, fmt.Sprintf("  budget %.2f USD, limit %.2f USD (%.0f%%), open reservations %.6f USD, left until the limit %.6f USD",
		log.Budget(provider), limit, usage.LimitShare*100, reserved, max(limit-all.cost()-reserved, 0)))
	if budget, limited := log.PerDay(provider); limited {
		today, err := log.SpentToday(provider)
		if err != nil {
			return nil, err
		}
		lines = append(lines, fmt.Sprintf("  today %.6f USD of %.2f USD per day", today, budget))
	}
	return lines, nil
}

func usageTable(entries []usage.Entry) []string {
	type key struct{ provider, model, purpose string }
	rows := make(map[key]*spending)
	for _, e := range entries {
		k := key{e.Provider, cmp.Or(e.Model, "None"), cmp.Or(e.Purpose, "None")}
		if rows[k] == nil {
			rows[k] = new(spending)
		}
		rows[k].add(e)
	}
	if len(rows) == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("%-10s %-20s %-24s %6s %10s %10s %12s", "provider", "model", "purpose", "calls", "tokens in", "tokens out", "USD")}
	sorted := slices.SortedFunc(maps.Keys(rows), func(a, b key) int {
		return cmp.Or(cmp.Compare(a.provider, b.provider), cmp.Compare(a.model, b.model), cmp.Compare(a.purpose, b.purpose))
	})
	for _, k := range sorted {
		row := rows[k]
		lines = append(lines, fmt.Sprintf("%-10s %-20s %-24s %6d %10d %10d %12.6f", k.provider, k.model, k.purpose, row.calls, row.in, row.out, row.cost()))
	}
	return lines
}

// nextModels says which Claude model the next live run uses, per thinker, and how a request counts against the limit.
func nextModels(path string) ([]string, error) {
	file, err := models.Load(path)
	if err != nil {
		return nil, err
	}
	fallback, perThinker := file.Claude(os.Getenv)
	source := "config/models.yaml"
	if os.Getenv("CHECKY_CLAUDE_MODEL") != "" {
		source = "CHECKY_CLAUDE_MODEL"
	}
	line := fmt.Sprintf("claude model of the next run (%s): %s", source, fallback)
	for _, id := range slices.Sorted(maps.Keys(perThinker)) {
		line += ", " + id + ": " + perThinker[id]
	}
	return []string{line, "every request reserves its worst case first. A retry is a new call with a new reservation."}, nil
}
