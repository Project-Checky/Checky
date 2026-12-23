// Package catalog is the one list of all thinkers.
package catalog

import (
	"cmp"
	"slices"

	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/answer"
	"github.com/Project-Checky/Checky/internal/thinkers/code"
	"github.com/Project-Checky/Checky/internal/thinkers/decisions"
	"github.com/Project-Checky/Checky/internal/thinkers/docscan"
	"github.com/Project-Checky/Checky/internal/thinkers/drift"
	"github.com/Project-Checky/Checky/internal/thinkers/facts"
	"github.com/Project-Checky/Checky/internal/thinkers/feeds"
	"github.com/Project-Checky/Checky/internal/thinkers/findings"
	"github.com/Project-Checky/Checky/internal/thinkers/history"
	"github.com/Project-Checky/Checky/internal/thinkers/judgment"
	"github.com/Project-Checky/Checky/internal/thinkers/news"
	"github.com/Project-Checky/Checky/internal/thinkers/team"
)

// topics are the packages of the thinkers.
var topics = []struct {
	thinkers func() []thinker.Thinker
	sources  func() []thinker.Source
}{
	{feeds.Thinkers, feeds.Sources},
	{docscan.Thinkers, docscan.Sources},
	{code.Thinkers, code.Sources},
	{history.Thinkers, history.Sources},
	{findings.Thinkers, findings.Sources},
	{drift.Thinkers, drift.Sources},
	{facts.Thinkers, facts.Sources},
	{team.Thinkers, team.Sources},
	{news.Thinkers, news.Sources},
	{decisions.Thinkers, decisions.Sources},
	{judgment.Thinkers, judgment.Sources},
	{answer.Thinkers, answer.Sources},
}

// All returns every thinker, sorted by id. thinker.Order puts them in run order. The thinkers are new values that serve
// one round at a time: some keep what they prepared until the round ends.
func All() ([]thinker.Registered, error) {
	var all []thinker.Registered
	for _, topic := range topics {
		hash, err := thinker.HashSources(topic.sources()...)
		if err != nil {
			return nil, err
		}
		for _, t := range topic.thinkers() {
			all = append(all, thinker.Register(t, hash))
		}
	}
	slices.SortFunc(all, func(a, b thinker.Registered) int { return cmp.Compare(a.Manifest.ID, b.Manifest.ID) })
	return all, nil
}
