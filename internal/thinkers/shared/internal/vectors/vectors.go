// Package vectors reads the reference data of the shared libraries: inputs and results of single functions.
package vectors

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
)

// Read returns the content of testdata/<name>.json next to the test.
func Read[T any](tb testing.TB, name string) T {
	tb.Helper()
	var value T
	data, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		tb.Fatal(err)
	}
	// an unknown name is an error: a field that nothing reads would make its test pass without a check
	options := json.JoinOptions(json.MatchCaseInsensitiveNames(true), json.RejectUnknownMembers(true))
	if err := json.Unmarshal(data, &value, options); err != nil {
		tb.Fatal(err)
	}
	return value
}
