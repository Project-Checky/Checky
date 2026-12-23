package cli

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"sync"
)

// printer writes lines to stdout or stderr, each one at once and whole: a reader acts on a line while the command goes on.
type printer struct {
	mu    sync.Mutex
	to    io.Writer
	broke func(error) // ends the command, because nobody reads it any more
}

// writeError says that stdout or stderr takes no more output.
type writeError struct {
	err error
}

func (e *writeError) Error() string { return "write the output: " + e.err.Error() }

func (e *writeError) Unwrap() error { return e.err }

// Write implements io.Writer.
func (p *printer) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n, err := p.to.Write(data)
	if err != nil {
		err = &writeError{err: err}
		p.broke(err)
	}
	return n, err
}

// line writes a text and a line break.
func (p *printer) line(text string) error {
	_, err := io.WriteString(p, text+"\n")
	return err
}

// say is line for callers that cannot fail. The command ends when the text cannot be written.
func (p *printer) say(text string) { _ = p.line(text) }

func (p *printer) linef(format string, args ...any) error {
	return p.line(fmt.Sprintf(format, args...))
}

// json writes a value on one line. The blanks behind the colons and commas are part of the form: the scripts under
// deploy/ search for "error": null.
func (p *printer) json(value any, options ...json.Options) error {
	options = append([]json.Options{jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true)}, options...)
	data, err := json.Marshal(value, options...)
	if err != nil {
		return fmt.Errorf("write the result: %w", err)
	}
	return p.line(string(data))
}
