package board

import (
	"math"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

// Relevance returns how much a note counts at asOf, from 0 to the weight of its kind. Decay is only a way to read:
// nothing on the board changes when it ages, and the same board and asOf give the same answer.
//
// An event fades with the half-life of its kind: weight x 0.5 ^ (age / half-life). States and decisions do not fade,
// they hold until something supersedes them. A note outside its period of validity or with an invalid time counts 0,
// and so does every note at the zero time.
func Relevance(n *note.Note, asOf time.Time) float64 {
	if n.Status == note.Superseded || n.Status == note.Rejected {
		return 0
	}
	from, err := isotime.Parse(n.ValidFrom)
	if err != nil || asOf.Before(from) || expired(n, asOf) {
		return 0
	}
	spec, found := kind.Lookup(n.Kind)
	if !found {
		return 1
	}
	if spec.TimeModel != kind.Event || spec.HalfLifeDays == 0 {
		return spec.Weight
	}
	days := asOf.Sub(from).Seconds() / 86400
	return spec.Weight * math.Pow(0.5, days/spec.HalfLifeDays)
}

func expired(n *note.Note, asOf time.Time) bool {
	if n.TimeModel == kind.Event || n.ValidTo == "" {
		return false
	}
	to, err := isotime.Parse(n.ValidTo)
	return err != nil || to.Before(asOf)
}
