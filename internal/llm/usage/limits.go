package usage

import (
	"github.com/Project-Checky/Checky/internal/llm"
	"strings"
)

// Limits are the budgets per provider in USD.
type Limits struct {
	Budget map[string]float64
	PerDay map[string]float64 // per UTC day. A provider without an entry has no limit per day
}

// LimitsFromEnv reads CHECKY_BUDGET_ANTHROPIC_USD, CHECKY_BUDGET_TYPESAFE_USD and the same with _PER_DAY_USD.
func LimitsFromEnv(env llm.Env) (Limits, error) {
	limits := Limits{Budget: map[string]float64{llm.Anthropic: 50, llm.TypeSafe: 10}, PerDay: map[string]float64{}}
	for _, provider := range llm.Providers() {
		name := "CHECKY_BUDGET_" + strings.ToUpper(provider)
		for variable, amounts := range map[string]map[string]float64{name + "_USD": limits.Budget, name + "_PER_DAY_USD": limits.PerDay} {
			amount, ok, err := env.USD(variable)
			if err != nil {
				return Limits{}, err
			}
			if ok {
				amounts[provider] = amount
			}
		}
	}
	return limits, nil
}
