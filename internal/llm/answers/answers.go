// Package answers keeps the answers of paid models by the request that got them.
//
// The board is rebuilt, not migrated, and a thinker whose code changed runs again. Both would pay a second time for
// an answer that is already known. So an answer is a file outside the board, named by the hash of its request (see
// llm.ClaudeRequest.Key). The same request gets the same answer without a call. Only live answers are kept
// (docs/adr/0316).
package answers

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Project-Checky/Checky/internal/atomicfile"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/internal/loose"
)

// Store is a folder of answers. A nil Store keeps nothing and knows nothing.
//
// The folder only grows, by one small file per request. It needs a clean-up when it gets large.
type Store struct {
	folder string
}

// New returns the store in folder. The folder need not exist.
func New(folder string) *Store {
	return &Store{folder: folder}
}

// FromEnv returns the store in the folder CHECKY_LLM_CACHE names, by default <data folder>/llm-answers. The value
// "off" switches it off: the store is nil then.
func FromEnv(env llm.Env, dataDir string) *Store {
	if strings.EqualFold(env("CHECKY_LLM_CACHE"), "off") {
		return nil
	}
	return New(env.Path("CHECKY_LLM_CACHE", filepath.Join(dataDir, "llm-answers")))
}

type file struct {
	Data     jsontext.Value `json:"data"`
	Model    *string        `json:"model"`
	Provider *string        `json:"provider"`
}

// Get returns the kept answer without tokens and cost: it was paid for by an earlier request. A file that cannot be
// read is no answer.
func (s *Store) Get(key string) (llm.Result, bool) {
	if s == nil {
		return llm.Result{}, false
	}
	data, err := os.ReadFile(s.path(key))
	if err != nil {
		return llm.Result{}, false
	}
	var kept file
	if err := loose.Unmarshal(data, &kept); err != nil || kept.Data == nil || kept.Model == nil || kept.Provider == nil {
		return llm.Result{}, false
	}
	return llm.Result{Data: kept.Data, Model: *kept.Model, Provider: *kept.Provider}, true
}

// Put keeps an answer. A folder that cannot be written costs the next request, not this run, so the caller may
// ignore the error.
func (s *Store) Put(key string, result llm.Result) error {
	if s == nil {
		return nil
	}
	data, err := loose.Marshal(file{Data: result.Data, Model: &result.Model, Provider: &result.Provider})
	if err != nil {
		return fmt.Errorf("keep an answer: %w", err)
	}
	return atomicfile.Write(s.path(key), data, 0o644)
}

// Forget drops answers, so the next run asks anew. A key without an answer is fine.
func (s *Store) Forget(keys ...string) error {
	if s == nil {
		return nil
	}
	var failed error
	for _, key := range keys {
		if err := os.Remove(s.path(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func (s *Store) path(key string) string {
	return filepath.Join(s.folder, key[:min(2, len(key))], key+".json")
}
