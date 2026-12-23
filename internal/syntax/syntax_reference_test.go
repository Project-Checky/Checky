package syntax_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/syntax"
)

// sample is one source file and what a reader found in it. The source is in the sample, or in a file of this machine
// for a comparison over many files.
type sample struct {
	Reader  string          `json:"reader"` // symbols | disabled | calls | routes | tokens
	Grammar syntax.Grammar  `json:"grammar"`
	Source  []byte          `json:"source,omitempty"`
	Path    string          `json:"path,omitempty"`
	Cut     int             `json:"cut,omitempty"`  // use only this many bytes, so the parser has to recover
	Root    string          `json:"root,omitempty"` // folder with the other classes, for routes
	Want    json.RawMessage `json:"want"`
}

// TestReference compares every reader with the results of the Python version of Checky, recorded before it was
// removed. CHECKY_SYNTAX_SAMPLES names another file of samples, for a comparison over whole repositories.
func TestReference(t *testing.T) {
	samples := readSamples(t)
	got := make([]string, len(samples))
	pool := syntax.NewPool(min(runtime.NumCPU(), 6))
	err := pool.Each(t.Context(), len(samples), func(ctx context.Context, parser *syntax.Parser, i int) error {
		text, err := samples[i].run(ctx, parser)
		if err != nil {
			text = "error: " + err.Error()
		}
		got[i] = text
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range samples {
		if diff := cmp.Diff(lines(t, string(s.Want)), lines(t, got[i])); diff != "" {
			t.Errorf("%s %s sample %d %s cut %d (-want +got):\n%s", s.Reader, s.Grammar, i, s.Path, s.Cut, diff)
		}
	}
}

func readSamples(t *testing.T) []sample {
	t.Helper()
	path := os.Getenv("CHECKY_SYNTAX_SAMPLES")
	if path == "" {
		path = filepath.Join("testdata", "samples.jsonl.gz")
	}
	zipped, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	unzipped, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		t.Fatal(err)
	}
	var samples []sample
	for decoder := json.NewDecoder(unzipped); decoder.More(); {
		var s sample
		if err := decoder.Decode(&s); err != nil {
			t.Fatal(err)
		}
		samples = append(samples, s)
	}
	return samples
}

func (s sample) run(ctx context.Context, parser *syntax.Parser) (string, error) {
	src := s.Source
	if s.Path != "" {
		var err error
		if src, err = os.ReadFile(s.Path); err != nil {
			return "", err
		}
	}
	if s.Cut > 0 {
		src = src[:s.Cut]
	}
	var result any
	var err error
	switch s.Reader {
	case "symbols":
		result, err = parser.Symbols(ctx, s.Grammar, src)
	case "disabled":
		result, err = parser.SwitchedOff(ctx, s.Grammar, src)
	case "calls":
		var calls []syntax.HTTPCall
		calls, err = parser.HTTPCalls(ctx, src)
		var texts []string
		for _, call := range calls {
			texts = append(texts, callText(call))
		}
		slices.Sort(texts)
		result = texts
	case "routes":
		result, err = parser.Routes(ctx, src, func(class string) (syntax.Constants, error) {
			return constantsBelow(ctx, parser, s.Root, class)
		})
	case "tokens":
		tokens := make([][]any, 0)
		for _, token := range syntax.Tokens(string(s.Grammar), src) {
			tokens = append(tokens, []any{token.Text, token.Line, token.End})
		}
		result = tokens
	default:
		err = fmt.Errorf("no reader %q", s.Reader)
	}
	if err != nil {
		return "", err
	}
	text, err := canon.Marshal(result)
	return string(text), err
}

// callText writes an open segment as "{}".
func callText(call syntax.HTTPCall) string {
	var text strings.Builder
	text.WriteString(call.Method + " ")
	for _, segment := range call.Path {
		if segment.Open {
			text.WriteString("/{}")
		} else {
			text.WriteString("/" + segment.Text)
		}
	}
	return text.String()
}

var (
	javaFilesMutex sync.Mutex
	javaFilesBelow = make(map[string]map[string][]string)
)

// javaFiles lists the Java files below a folder by their base name.
func javaFiles(root string) (map[string][]string, error) {
	javaFilesMutex.Lock()
	defer javaFilesMutex.Unlock()
	if files, ok := javaFilesBelow[root]; ok {
		return files, nil
	}
	files := make(map[string][]string)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".java") {
			files[entry.Name()] = append(files[entry.Name()], path)
		}
		return err
	})
	javaFilesBelow[root] = files
	return files, err
}

func constantsBelow(ctx context.Context, parser *syntax.Parser, root, class string) (syntax.Constants, error) {
	if root == "" {
		return nil, nil
	}
	files, err := javaFiles(root)
	if err != nil {
		return nil, err
	}
	path := "/" + strings.ReplaceAll(class, ".", "/") + ".java"
	var found []string
	for _, file := range files[filepath.Base(path)] {
		if strings.HasSuffix(file, path) {
			found = append(found, file)
		}
	}
	if len(found) != 1 {
		return nil, nil
	}
	src, err := os.ReadFile(found[0])
	if err != nil {
		return nil, err
	}
	return parser.Constants(ctx, src, class)
}

// lines formats JSON with one value on a line, so a difference is short.
func lines(t *testing.T, text string) []string {
	t.Helper()
	if strings.HasPrefix(text, "error: ") {
		return []string{text}
	}
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("%v in %.200s", err, text)
	}
	pretty, err := json.MarshalIndent(value, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(pretty), "\n")
}
