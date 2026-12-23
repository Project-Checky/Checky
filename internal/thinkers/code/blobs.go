package code

import (
	"cmp"
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"

	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// blobsPerWorker keeps a small snapshot from starting a Git process per processor: each worker reads through its own.
const blobsPerWorker = 40

// useBlob works on the blob with index i, whose content it gets from read. It runs on several goroutines at once.
type useBlob func(ctx context.Context, parser *syntax.Parser, i int, read func() ([]byte, error)) error

// eachBlob calls use for every blob, on all processors and in no particular order. The first error ends it.
func eachBlob(ctx context.Context, git *gitrepo.Repo, blobs []string, use useBlob) (err error) {
	if len(blobs) == 0 {
		return nil
	}
	workers := min(runtime.GOMAXPROCS(0), 1+len(blobs)/blobsPerWorker)
	readers := make(chan *gitrepo.BlobReader, workers)
	for range workers {
		readers <- git.NewBlobReader()
	}
	defer func() {
		for range workers {
			err = errors.Join(err, (<-readers).Close())
		}
	}()
	return syntax.NewPool(workers).Each(ctx, len(blobs), func(ctx context.Context, parser *syntax.Parser, i int) error {
		return use(ctx, parser, i, func() ([]byte, error) {
			reader := <-readers // never waits: there are as many readers as parsers
			defer func() { readers <- reader }()
			return reader.Read(ctx, blobs[i])
		})
	})
}

// maxUnreadable is how many unreadable files of a snapshot are put on record.
const maxUnreadable = 20

// unreadable collects the files the parser fails on: one odd file must cost that file and not the snapshot.
type unreadable struct {
	mu    sync.Mutex
	files []unreadableFile
}

type unreadableFile struct {
	path string
	err  error
}

// add notes that a file could not be read. It returns an error only when the run is over, which looks like a failure of
// every file that is being parsed.
func (u *unreadable) add(ctx context.Context, path string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.files = append(u.files, unreadableFile{path, err})
	return nil
}

// report puts the files on record as refused items of a kind.
func (u *unreadable) report(rc *thinker.Run, kindName string) {
	slices.SortFunc(u.files, func(a, b unreadableFile) int { return cmp.Compare(a.path, b.path) })
	for _, file := range u.files[:min(len(u.files), maxUnreadable)] {
		rc.Reject(note.Rejection{What: "file", Reason: "could not be read or parsed", Kind: kindName, Summary: file.path})
		rc.Logf("%s: %v", file.path, file.err)
	}
}

// deref returns the value of a text that can be null, "" for null.
func deref(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}
