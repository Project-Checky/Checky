package live

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm"
)

func source(env map[string]string) Source {
	return Source{Env: func(name string) string { return env[name] }, ConfigDir: "../../../testdata/config", DataDir: "/data"}
}

func TestLoad(t *testing.T) {
	t.Parallel()
	settings, err := Load(source(map[string]string{"ANTHROPIC_API_KEY": claudeKey, "TYPESAFE_API_KEY": jevKey}))
	if err != nil {
		t.Fatal(err)
	}
	if settings.AnthropicKey != claudeKey || settings.TypeSafeKey != jevKey || settings.ClaudeModel != "claude-haiku-5-5" ||
		settings.AnthropicBaseURL != "https://api.anthropic.com" || settings.TypeSafeBaseURL != "https://api.typesafe.ai" ||
		settings.JevModel != "jev-latest" || settings.JevPath != "/v1/systemone" || settings.UsageLog != "/data/llm-usage.jsonl" ||
		settings.Limits.Budget[llm.Anthropic] != 50 || settings.Limits.Budget[llm.TypeSafe] != 10 {
		t.Errorf("defaults: %+v", settings)
	}
	settings, err = Load(source(map[string]string{
		"ANTHROPIC_BASE_URL": "https://proxy/anthropic", "CHECKY_CLAUDE_MODEL": "claude-sonnet-5-5", "CHECKY_CLAUDE_EFFORT": "low",
		"TYPESAFE_BASE_URL": "https://proxy", "CHECKY_JEV_PATH": "/decisions", "CHECKY_JEV_MODEL": "jev-1.14",
		"CHECKY_BUDGET_ANTHROPIC_USD": "5", "CHECKY_PRICES": "check24", "CHECKY_USAGE_LOG": "/u.jsonl",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if settings.AnthropicBaseURL != "https://proxy/anthropic" || settings.ClaudeModel != "claude-sonnet-5-5" || len(settings.ClaudeModels) != 0 ||
		settings.TypeSafeBaseURL != "https://proxy" || settings.JevPath != "/decisions" || settings.Limits.Budget[llm.Anthropic] != 5 ||
		settings.Prices[llm.TypeSafe]["jev"].Input != 0.05 || settings.UsageLog != "/u.jsonl" {
		t.Errorf("got %+v", settings)
	}
	if got := New(settings).Identity("judge.finding"); got != "live:claude-sonnet-5-5:low:jev-1.14" {
		t.Errorf("identity %s", got)
	}
}

func TestEffortOfAThinker(t *testing.T) {
	t.Parallel()
	settings := Settings{ClaudeEffort: "low", ClaudeEfforts: map[string]string{"judge.finding": "xhigh"}}
	for _, tt := range []struct{ purpose, own, want string }{
		{"judge.finding", "low", "xhigh"}, {"adr.retro", "medium", "medium"}, {"adr.retro", "", "low"},
	} {
		if got := settings.claudeEffort(tt.purpose, tt.own); got != tt.want {
			t.Errorf("%s with %q: %s", tt.purpose, tt.own, got)
		}
	}
}

func TestOpen(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		mode string
		env  map[string]string
		want llm.Mode
	}{
		{"", nil, llm.ModeOff},
		{"", map[string]string{"ANTHROPIC_API_KEY": "k"}, llm.ModeLive},
		{"", map[string]string{"TYPESAFE_API_KEY": "k"}, llm.ModeLive},
		{"", map[string]string{"TYPESAFE_API_KEY": "k", "CHECKY_LLM_MODE": "Fake"}, llm.ModeFake},
		{"off", map[string]string{"CHECKY_LLM_MODE": "live"}, llm.ModeOff},
		{"LIVE", nil, llm.ModeLive},
		{"on", nil, llm.ModeOff}, // an unknown mode is off
	} {
		gateway, err := Open(tt.mode, source(tt.env))
		if err != nil {
			t.Fatal(err)
		}
		if gateway.Mode() != tt.want {
			t.Errorf("%q with %v: %s, want %s", tt.mode, tt.env, gateway.Mode(), tt.want)
		}
	}
	if _, err := Open("live", source(map[string]string{"CHECKY_PRICES": "nowhere"})); !errors.Is(err, llm.ErrUnavailable) {
		t.Errorf("an unknown price set: %v", err)
	}
	missing := Source{Env: os.Getenv, ConfigDir: filepath.Join(t.TempDir(), "no")}
	if _, err := Open("live", missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no models.yaml: %v", err)
	}
}
