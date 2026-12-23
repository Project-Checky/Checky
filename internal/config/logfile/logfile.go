// Package logfile writes the log of Checky: what every command did, with the full error of every run that broke.
//
// All commands write to one file, rotated at 10 MB, five old files kept. A line has the time in UTC, the level, the
// process, the command and the part of the program. What a command prints stays as it is: the log is for finding out
// afterwards what went wrong (docs/adr/0293).
package logfile

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
)

const (
	maxBytes = 10_000_000
	keep     = 5
)

// Setup returns the logger of this process. command is the command line as the log shows it, for example "checky run
// shop", so the lines of two commands that run at once can be told apart. level is the value of CHECKY_LOG_LEVEL,
// empty for INFO. When the file cannot be written, that is said once on stderr and the log goes there. Close the file
// at the end.
func Setup(path, level, command string, stderr io.Writer) (*slog.Logger, io.Closer, error) {
	minimum, err := parseLevel(level)
	if err != nil {
		return nil, nil, err
	}
	file, err := openRotating(path, maxBytes, keep)
	if err != nil {
		if _, err := fmt.Fprintf(stderr, "the log file cannot be written, logging goes to stderr: %v\n", err); err != nil {
			return nil, nil, fmt.Errorf("set up the log: %w", err)
		}
		return slog.New(newHandler(stderr, minimum, command)), io.NopCloser(nil), nil
	}
	return slog.New(newHandler(file, minimum, command)), file, nil
}

// levelNames are the names a line shows.
var levelNames = []struct {
	level slog.Level
	name  string
}{{slog.LevelError, "ERROR"}, {slog.LevelWarn, "WARNING"}, {slog.LevelInfo, "INFO"}, {slog.LevelDebug, "DEBUG"}}

func levelName(level slog.Level) string {
	for _, known := range levelNames {
		if level >= known.level {
			return known.name
		}
	}
	return "DEBUG"
}

func parseLevel(text string) (slog.Level, error) {
	switch name := strings.ToUpper(text); name {
	case "":
		return slog.LevelInfo, nil
	case "WARN":
		return slog.LevelWarn, nil
	case "CRITICAL", "FATAL":
		return slog.LevelError + 4, nil
	default:
		for _, known := range levelNames {
			if name == known.name {
				return known.level, nil
			}
		}
		return 0, fmt.Errorf("CHECKY_LOG_LEVEL is DEBUG, INFO, WARNING, ERROR or CRITICAL, not %q", text)
	}
}
