package logfile

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "checky.log")
	logger, file, err := Setup(path, "", "checky run shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	runner := Part(logger, "runner")
	runner.Info("shop: round started by run")
	runner.Debug("not shown")
	runner.With("repo", "shop").Error("run failed", "error", errors.New("first line\nsecond line"), "note", "a b", "n", 3)
	logger.WithGroup("g").Warn("careful", slog.Group("in", "k", "v"))
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	want := regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ INFO    pid=\d+ checky run shop checky\.runner: shop: round started by run
\S+Z ERROR   pid=\d+ checky run shop checky\.runner: run failed repo=shop error=first line
second line note="a b" n=3
\S+Z WARNING pid=\d+ checky run shop checky: careful g\.in\.k=v
$`)
	if text := read(t, path); !want.MatchString(text) {
		t.Errorf("got:\n%s", text)
	}
}

func TestLevel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checky.log")
	logger, file, err := Setup(path, "warning", "checky", nil)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("no")
	logger.Warn("yes")
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if text := read(t, path); strings.Contains(text, "no") || !strings.Contains(text, "yes") {
		t.Errorf("got %q", text)
	}
	if _, _, err := Setup(path, "loud", "checky", nil); err == nil {
		t.Error("an unknown level is accepted")
	}
}

func TestAFileThatCannotBeWrittenLeavesTheCommandRunning(t *testing.T) {
	var stderr bytes.Buffer
	logger, file, err := Setup(t.TempDir(), "", "checky", &stderr) // a folder is no file
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("still here")
	if err := file.Close(); err != nil {
		t.Error(err)
	}
	text := stderr.String()
	if !strings.HasPrefix(text, "the log file cannot be written, logging goes to stderr: ") || !strings.Contains(text, "still here") {
		t.Errorf("got %q", text)
	}
}

func TestRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checky.log")
	file, err := openRotating(path, 20, 2)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		if _, err := fmt.Fprintf(file, "line %d\n", i); err != nil { // two lines fit
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{path: "line 6\n", path + ".1": "line 4\nline 5\n", path + ".2": "line 2\nline 3\n"} {
		if got := read(t, name); got != want {
			t.Errorf("%s: %q, want %q", filepath.Base(name), got, want)
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Error("a file too many is kept")
	}
}

// Each writer has the file open on its own, as two processes have.
func TestTwoWritersLoseNoLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checky.log")
	const writers, lines = 4, 50
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			file, err := openRotating(path, 200, 100)
			if err != nil {
				t.Error(err)
				return
			}
			for i := range lines {
				if _, err := fmt.Fprintf(file, "writer %d line %d\n", w, i); err != nil {
					t.Error(err)
				}
			}
			if err := file.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	files, err := filepath.Glob(path + "*")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, name := range files {
		text := read(t, name)
		if len(text) >= 200 {
			t.Errorf("%s has %d bytes", name, len(text))
		}
		for line := range strings.Lines(text) {
			seen[line] = true
		}
	}
	if len(seen) != writers*lines {
		t.Errorf("%d of %d lines", len(seen), writers*lines)
	}
}
