package llm

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Env looks up an environment variable, as os.Getenv does. For every variable of the models an empty value means
// that it is not set.
type Env func(name string) string

// Path returns the path a variable names, with a leading ~ for the home folder, or fallback when it is not set.
func (e Env) Path(name, fallback string) string {
	path := e(name)
	if path == "" {
		return fallback
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// USD returns the amount a variable names. ok is false when it is not set.
func (e Env) USD(name string) (amount float64, ok bool, err error) {
	text := strings.TrimSpace(e(name))
	if text == "" {
		return 0, false, nil
	}
	amount, err = strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(amount) {
		return 0, false, fmt.Errorf("%s must be an amount in USD, not %q", name, text)
	}
	return amount, true, nil
}
