package answers_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/answers"
)

const key = "ab12"

func TestStore(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(t.TempDir(), "answers")
	store := answers.New(folder)
	if _, ok := store.Get(key); ok {
		t.Fatal("an empty store knows an answer")
	}
	paid := llm.Result{Data: []byte(`{"b":"<ü>","a":1.50}`), Model: "m", Provider: "anthropic", InputTokens: 5, CostUSD: 1}
	if err := store.Put(key, paid); err != nil {
		t.Fatal(err)
	}
	kept, ok := store.Get(key)
	if !ok || string(kept.Data) != string(paid.Data) || kept.Model != "m" || kept.Provider != "anthropic" {
		t.Errorf("got %+v, %v", kept, ok)
	}
	if kept.InputTokens != 0 || kept.CostUSD != 0 {
		t.Error("a kept answer costs nothing")
	}
	if err := store.Forget(key, "cd34"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get(key); ok {
		t.Error("the answer was not forgotten")
	}
}

func TestUnreadableFileIsNoAnswer(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	if err := os.Mkdir(filepath.Join(folder, "ab"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "{", `{"data":{}}`, `{"data":{},"model":5,"provider":"p"}`} {
		if err := os.WriteFile(filepath.Join(folder, "ab", key+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := answers.New(folder).Get(key); ok {
			t.Errorf("%q was taken for an answer", text)
		}
	}
}

func TestFromEnv(t *testing.T) {
	t.Parallel()
	data, other := t.TempDir(), t.TempDir()
	for _, tt := range []struct{ value, folder string }{{"", filepath.Join(data, "llm-answers")}, {other, other}} {
		store := answers.FromEnv(func(string) string { return tt.value }, data)
		if err := store.Put(key, llm.Result{Data: []byte("1")}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(tt.folder, "ab", key+".json")); err != nil {
			t.Error(err)
		}
	}
	off := answers.FromEnv(func(string) string { return "OFF" }, data)
	if off != nil {
		t.Fatal("the store is not off")
	}
	if err := off.Put(key, llm.Result{}); err != nil {
		t.Error(err)
	}
	if _, ok := off.Get(key); ok || off.Forget(key) != nil {
		t.Error("a store that is off must do nothing")
	}
}
