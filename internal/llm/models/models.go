// Package models reads config/models.yaml: the prices of the paid models, and which Claude model and which effort
// each thinker gets.
package models

import (
	"fmt"
	"maps"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// DefaultClaude is the Claude model when the file names no default.
const DefaultClaude = "claude-haiku-5-5"

// Config is the content of the file.
type Config struct {
	claude     map[string]string // thinker id, or "default", to model
	efforts    map[string]string
	priceSets  map[string]map[string]map[string]map[string]float64 // set, provider, model, field
	cacheRead  float64
	cacheWrite float64
}

// Load reads the file at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("models: %w", err)
	}
	file := struct {
		Claude     map[string]string                                   `yaml:"claude_models"`
		Efforts    map[string]string                                   `yaml:"claude_efforts"`
		CacheRead  float64                                             `yaml:"cache_read_factor"`
		CacheWrite float64                                             `yaml:"cache_write_factor"`
		PriceSets  map[string]map[string]map[string]map[string]float64 `yaml:"price_sets"`
	}{CacheRead: 0.1, CacheWrite: 1.25}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("models: %s: %w", path, err)
	}
	empty := func(_, value string) bool { return value == "" }
	maps.DeleteFunc(file.Claude, empty)
	maps.DeleteFunc(file.Efforts, empty)
	return &Config{claude: file.Claude, efforts: file.Efforts, priceSets: file.PriceSets,
		cacheRead: file.CacheRead, cacheWrite: file.CacheWrite}, nil
}

// Claude returns the model for thinkers without a line of their own, and the model per thinker id where it is
// another one. CHECKY_CLAUDE_MODEL overrides the file: one model for every thinker.
func (c *Config) Claude(env llm.Env) (fallback string, perThinker map[string]string) {
	if forced := env("CHECKY_CLAUDE_MODEL"); forced != "" {
		return forced, map[string]string{}
	}
	fallback = DefaultClaude
	if named, ok := c.claude["default"]; ok {
		fallback = named
	}
	perThinker = map[string]string{}
	for thinker, model := range c.claude {
		if thinker != "default" && model != fallback {
			perThinker[thinker] = model
		}
	}
	return fallback, perThinker
}

// Efforts returns the effort per thinker id. It wins over the effort a thinker names in its own request. A thinker
// without a line keeps its own effort, else CHECKY_CLAUDE_EFFORT, else the effort of the model (docs/adr/0226).
func (c *Config) Efforts() map[string]string {
	return maps.Clone(c.efforts)
}

// Prices returns the price set named by CHECKY_PRICES, by default "direct".
func (c *Config) Prices(env llm.Env) (Prices, error) {
	name := env("CHECKY_PRICES")
	if name == "" {
		name = "direct"
	}
	set, ok := c.priceSets[name]
	if !ok {
		return nil, llm.Errorf(llm.ErrUnavailable, "config/models.yaml has no price set %s", textutil.Quote(name))
	}
	prices := Prices{}
	for provider, rows := range set {
		prices[provider] = map[string]Price{}
		for model, row := range rows {
			price, err := c.price(row)
			if err != nil {
				return nil, fmt.Errorf("config/models.yaml: price of %s in the set %s: %w", model, name, err)
			}
			prices[provider][model] = price
		}
	}
	return prices, nil
}

// price refuses a field it does not know and a missing one: a typing error must not make requests look cheap.
func (c *Config) price(row map[string]float64) (Price, error) {
	price := Price{CacheReadFactor: c.cacheRead, CacheWriteFactor: c.cacheWrite}
	for _, required := range []string{"input", "output"} {
		if _, ok := row[required]; !ok {
			return Price{}, fmt.Errorf("%s is missing", required)
		}
	}
	for name, value := range row {
		switch name {
		case "input":
			price.Input = value
		case "output":
			price.Output = value
		case "long_from":
			price.LongFrom = int(value)
		case "long_input":
			price.LongInput = value
		case "long_output":
			price.LongOutput = value
		default:
			return Price{}, fmt.Errorf("unknown field %s", name)
		}
	}
	return price, nil
}

// Prices holds the price per provider and model.
type Prices map[string]map[string]Price

// For returns the price of the longest key the model id starts with. A model without a price must not be called.
func (p Prices) For(provider, model string) (Price, error) {
	best, found := "", false
	for key := range p[provider] {
		if strings.HasPrefix(model, key) && (!found || len(key) > len(best)) {
			best, found = key, true
		}
	}
	if !found {
		return Price{}, llm.Errorf(llm.ErrUnavailable, "no price for %s model %s in config/models.yaml, so it is not called",
			provider, textutil.Quote(model))
	}
	return p[provider][best], nil
}

// Price is in USD per 1M tokens. The long rates apply to a whole request when its prompt has more than LongFrom
// tokens. LongFrom 0 means there is no long rate.
type Price struct {
	Input, Output         float64
	LongFrom              int
	LongInput, LongOutput float64
	CacheReadFactor       float64 // share of the input price for a token read from the cache
	CacheWriteFactor      float64 // and for one written to it
}

// Tokens are the counts one request is billed for.
type Tokens struct {
	Input      int // neither read from nor written to the cache
	Output     int
	CacheRead  int
	CacheWrite int
}

// Prompt returns all tokens that went in.
func (t Tokens) Prompt() int { return t.Input + t.CacheRead + t.CacheWrite }

// Cost returns the cost of one request in USD.
func (p Price) Cost(t Tokens) float64 {
	input, output := p.Input, p.Output
	if p.LongFrom > 0 && t.Prompt() > p.LongFrom {
		input, output = p.LongInput, p.LongOutput
	}
	// the conversions keep the compiler from joining a multiplication and an addition, which some processors round
	// differently
	weighted := float64(t.Input) + float64(float64(t.CacheRead)*p.CacheReadFactor) + float64(float64(t.CacheWrite)*p.CacheWriteFactor)
	return textutil.Round((float64(weighted*input)+float64(float64(t.Output)*output))/1_000_000, 8)
}
