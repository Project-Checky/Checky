package logfile

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

// partKey is the attribute with the part of the program a line comes from.
const partKey = "part"

// Part returns a logger for one part of the program: its lines carry "checky.<name>".
func Part(logger *slog.Logger, name string) *slog.Logger {
	return logger.With(partKey, name)
}

// handler writes "2026-01-01T00:00:00Z INFO    pid=1 checky run shop checky.runner: message key=value".
type handler struct {
	out     io.Writer
	mu      *sync.Mutex // shared by the handlers made from this one
	minimum slog.Level
	command string
	part    string
	attrs   string // " key=value ..." of the attributes given with With
	group   string // prefix of the keys, with its dot
}

func newHandler(out io.Writer, minimum slog.Level, command string) *handler {
	return &handler{out: out, mu: &sync.Mutex{}, minimum: minimum, command: command, part: "checky"}
}

func (h *handler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.minimum
}

func (h *handler) Handle(_ context.Context, record slog.Record) error {
	var attrs strings.Builder
	record.Attrs(func(attr slog.Attr) bool {
		writeAttr(&attrs, h.group, attr)
		return true
	})
	line := fmt.Sprintf("%s %-7s pid=%d %s %s: %s%s%s\n", record.Time.UTC().Format("2006-01-02T15:04:05Z"),
		levelName(record.Level), os.Getpid(), h.command, h.part, record.Message, h.attrs, attrs.String())
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.out, line)
	return err
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	var text strings.Builder
	for _, attr := range attrs {
		if attr.Key == partKey && h.group == "" {
			next.part = "checky." + attr.Value.String()
			continue
		}
		writeAttr(&text, h.group, attr)
	}
	next.attrs += text.String()
	return &next
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.group += name + "."
	return &next
}

func writeAttr(out *strings.Builder, prefix string, attr slog.Attr) {
	value := attr.Value.Resolve()
	if attr.Equal(slog.Attr{}) {
		return
	}
	if value.Kind() == slog.KindGroup {
		if attr.Key != "" {
			prefix += attr.Key + "."
		}
		for _, member := range value.Group() {
			writeAttr(out, prefix, member)
		}
		return
	}
	text := value.String()
	if value.Kind() == slog.KindTime {
		text = value.Time().UTC().Format(time.RFC3339Nano)
	}
	// a stack trace or a long error keeps its lines, so it can be read in the file
	if text == "" || (strings.ContainsAny(text, " =\"") && !strings.Contains(text, "\n")) {
		text = fmt.Sprintf("%q", text)
	}
	out.WriteString(" " + prefix + attr.Key + "=" + text)
}
