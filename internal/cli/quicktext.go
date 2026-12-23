package cli

import (
	"os"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/quicktext"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// writer returns what chat and explain get their texts from.
func (a *app) writer(o options) *quicktext.Writer {
	return &quicktext.Writer{
		Dirs: a.dirs,
		Open: func() (llm.Gateway, error) { return a.setup(o).Models(os.Getenv) },
	}
}

// spentLine is the last line behind a text on the terminal.
func spentLine(s quicktext.Spent) string {
	return s.Model + ", " + textutil.Fixed(s.Seconds, 2) + " s, " + textutil.Fixed(s.CostUSD, 6) + " USD"
}
