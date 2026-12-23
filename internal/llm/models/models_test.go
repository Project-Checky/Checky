package models_test

import (
	"encoding/json/v2"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/models"
)

func env(values map[string]string) llm.Env {
	return func(name string) string { return values[name] }
}

func load(t *testing.T, path string) *models.Config {
	t.Helper()
	config, err := models.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func prices(t *testing.T, set string) models.Prices {
	t.Helper()
	found, err := load(t, "../../../testdata/config/models.yaml").Prices(env(map[string]string{"CHECKY_PRICES": set}))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestCostAsInTheReference(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../testdata/vectors/usage.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Costs []struct {
			Prices   string  `json:"prices"`
			Provider string  `json:"provider"`
			Model    string  `json:"model"`
			Tokens   [4]int  `json:"tokens"`
			Cost     float64 `json:"cost"`
		} `json:"costs"`
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	sets := map[string]models.Prices{"direct": prices(t, ""), "check24": prices(t, "check24")}
	for _, tt := range vectors.Costs {
		price, err := sets[tt.Prices].For(tt.Provider, tt.Model)
		if err != nil {
			t.Fatal(err)
		}
		tokens := models.Tokens{Input: tt.Tokens[0], Output: tt.Tokens[1], CacheRead: tt.Tokens[2], CacheWrite: tt.Tokens[3]}
		if got := price.Cost(tokens); got != tt.Cost {
			t.Errorf("%s %s %v: got %v, want %v", tt.Prices, tt.Model, tt.Tokens, got, tt.Cost)
		}
	}
}

func TestCost(t *testing.T) {
	t.Parallel()
	direct := prices(t, "direct")
	for _, tt := range []struct {
		provider, model string
		tokens          models.Tokens
		want            float64
	}{
		{llm.Anthropic, "claude-haiku-5-5", models.Tokens{Input: 1_000_000}, 0.50}, // above 100,000 prompt tokens: the long rate
		{llm.Anthropic, "claude-haiku-5-5", models.Tokens{Input: 100_000, Output: 1000}, 0.0105},
		{llm.Anthropic, "claude-haiku-5-5", models.Tokens{Input: 100_001, Output: 1000}, 0.0525005},
		{llm.Anthropic, "claude-sonnet-5-5", models.Tokens{Input: 1_000_000, Output: 1_000_000}, 12},
		{llm.Anthropic, "claude-opus-5-5", models.Tokens{Input: 1_000_000, Output: 1_000_000}, 24},
		{llm.Anthropic, "claude-sonnet-5-5", models.Tokens{CacheRead: 1_000_000, CacheWrite: 1_000_000}, 2.7},
		{llm.TypeSafe, "jev-1.14.0", models.Tokens{Input: 1_000_000, Output: 500}, 0.042},
	} {
		price, err := direct.For(tt.provider, tt.model)
		if err != nil {
			t.Fatal(err)
		}
		if got := price.Cost(tt.tokens); got != tt.want {
			t.Errorf("%s %+v: got %v, want %v", tt.model, tt.tokens, got, tt.want)
		}
	}
	if _, err := direct.For(llm.Anthropic, "claude-unknown-9"); !errors.Is(err, llm.ErrUnavailable) || !strings.Contains(err.Error(), "no price") {
		t.Errorf("a model without a price: %v", err)
	}
	_, err := load(t, "../../../testdata/config/models.yaml").Prices(env(map[string]string{"CHECKY_PRICES": "nowhere"}))
	if !errors.Is(err, llm.ErrUnavailable) || err.Error() != "config/models.yaml has no price set 'nowhere'" {
		t.Errorf("an unknown price set: %v", err)
	}
}

func TestModelAndEffortPerThinker(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "models.yaml")
	text := `
claude_models: {default: claude-sonnet-5-5, judge.finding: claude-opus-5-5, topic.cluster: claude-sonnet-5-5, adr.retro: }
claude_efforts: {judge.finding: xhigh, adr.retro: }
price_sets: {direct: {anthropic: {claude: {input: 1, output: 2, long_frm: 3}}}, short: {anthropic: {claude: {input: 1}}}}
`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	config := load(t, path)
	fallback, perThinker := config.Claude(env(nil))
	if fallback != "claude-sonnet-5-5" || !maps.Equal(perThinker, map[string]string{"judge.finding": "claude-opus-5-5"}) {
		t.Errorf("got %s, %v", fallback, perThinker)
	}
	fallback, perThinker = config.Claude(env(map[string]string{"CHECKY_CLAUDE_MODEL": "claude-haiku-5-5"}))
	if fallback != "claude-haiku-5-5" || len(perThinker) != 0 {
		t.Errorf("forced: got %s, %v", fallback, perThinker)
	}
	if efforts := config.Efforts(); !maps.Equal(efforts, map[string]string{"judge.finding": "xhigh"}) {
		t.Errorf("efforts: %v", efforts)
	}
	for set, want := range map[string]string{"direct": "unknown field long_frm", "short": "output is missing"} {
		if _, err := config.Prices(env(map[string]string{"CHECKY_PRICES": set})); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", set, err, want)
		}
	}
}

// The files of the repository: Haiku by default, and no thinker waits long for the box line and the quick chat answer
// (docs/adr/0305, 0310).
func TestFilesOfTheRepository(t *testing.T) {
	t.Parallel()
	config := load(t, "../../../config/models.yaml")
	if fallback, perThinker := config.Claude(env(nil)); fallback != "claude-haiku-5-5" || perThinker["judge.finding"] != "claude-sonnet-5-5" {
		t.Errorf("got %s, %v", fallback, perThinker)
	}
	if efforts := config.Efforts(); !maps.Equal(efforts, map[string]string{"box.explain": "low", "chat.quick": "low"}) {
		t.Errorf("efforts: %v", efforts)
	}
	if _, err := load(t, "../../../deploy/models.yaml").Prices(env(nil)); err != nil {
		t.Error(err)
	}
}
