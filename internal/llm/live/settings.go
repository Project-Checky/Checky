package live

import (
	"path/filepath"
	"strings"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/models"
	"github.com/Project-Checky/Checky/internal/llm/usage"
)

// Settings say which services and models are called and what they may cost.
type Settings struct {
	AnthropicKey     string
	AnthropicBearer  bool // send the key as a bearer token, for a proxy that does not take x-api-key
	AnthropicBaseURL string

	ClaudeModel   string            // for every thinker without an entry in ClaudeModels
	ClaudeModels  map[string]string // thinker id to model
	ClaudeEffort  string            // for a request that names none. May be empty
	ClaudeEfforts map[string]string // thinker id to effort, wins over the request

	TypeSafeKey     string
	TypeSafeBaseURL string
	JevPath         string
	JevModel        string

	UsageLog string
	Limits   usage.Limits
	Prices   models.Prices
}

// Source is where the settings come from.
type Source struct {
	Env       llm.Env
	ConfigDir string // holds models.yaml
	DataDir   string // holds the usage log unless the environment names another place
}

// Load reads the settings from models.yaml and the environment.
func Load(source Source) (Settings, error) {
	env := source.Env
	config, err := models.Load(filepath.Join(source.ConfigDir, "models.yaml"))
	if err != nil {
		return Settings{}, err
	}
	prices, err := config.Prices(env)
	if err != nil {
		return Settings{}, err
	}
	limits, err := usage.LimitsFromEnv(env)
	if err != nil {
		return Settings{}, err
	}
	model, perThinker := config.Claude(env)
	or := func(name, fallback string) string {
		if value := env(name); value != "" {
			return value
		}
		return fallback
	}
	return Settings{
		AnthropicKey:     env("ANTHROPIC_API_KEY"),
		AnthropicBearer:  strings.EqualFold(env("CHECKY_ANTHROPIC_AUTH"), "bearer"),
		AnthropicBaseURL: or("ANTHROPIC_BASE_URL", "https://api.anthropic.com"),
		ClaudeModel:      model,
		ClaudeModels:     perThinker,
		ClaudeEffort:     env("CHECKY_CLAUDE_EFFORT"),
		ClaudeEfforts:    config.Efforts(),
		TypeSafeKey:      env("TYPESAFE_API_KEY"),
		TypeSafeBaseURL:  or("TYPESAFE_BASE_URL", "https://api.typesafe.ai"),
		JevPath:          or("CHECKY_JEV_PATH", "/v1/systemone"),
		JevModel:         or("CHECKY_JEV_MODEL", "jev-latest"),
		UsageLog:         usage.Path(env, source.DataDir),
		Limits:           limits,
		Prices:           prices,
	}, nil
}

// claudeModel returns the model of one thinker.
func (s *Settings) claudeModel(purpose string) string {
	if model := s.ClaudeModels[purpose]; model != "" {
		return model
	}
	return s.ClaudeModel
}

// claudeEffort returns the effort of one thinker: its line in the configuration, else the effort of its request, else
// the default. Empty means that none is sent.
func (s *Settings) claudeEffort(purpose, own string) string {
	for _, effort := range []string{s.ClaudeEfforts[purpose], own} {
		if effort != "" {
			return effort
		}
	}
	return s.ClaudeEffort
}

// Open returns the gateway for a mode: "off", "fake" or "live". An empty mode is CHECKY_LLM_MODE, and without it live
// when there is a key and off when there is none. Any other text switches the models off.
func Open(mode string, source Source) (llm.Gateway, error) {
	if mode == "" {
		mode = source.Env("CHECKY_LLM_MODE")
	}
	if mode == "" && (source.Env("ANTHROPIC_API_KEY") != "" || source.Env("TYPESAFE_API_KEY") != "") {
		mode = string(llm.ModeLive)
	}
	switch llm.Mode(strings.ToLower(mode)) {
	case llm.ModeFake:
		return llm.Fake{}, nil
	case llm.ModeLive:
		settings, err := Load(source)
		if err != nil {
			return nil, err
		}
		return New(settings), nil
	default:
		return llm.Off{}, nil
	}
}
