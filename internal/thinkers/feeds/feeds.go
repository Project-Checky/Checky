// Package feeds holds the thinkers that read a source outside the board, such as Git, the GitHub cache or the repo file,
// and write what it says as notes.
package feeds

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{
		feedGit{},
		feedConfig{},
		feedGithub{},
		feedCI{},
		feedPullReview{},
		feedDiscussion{},
		feedReviews{},
	}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{{Package: "internal/thinkers/feeds", Files: files}}
}
