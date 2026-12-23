package board

import (
	"compress/gzip"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sync"

	"github.com/Project-Checky/Checky/internal/atomicfile"
	"github.com/Project-Checky/Checky/internal/note"
)

// cachedAttachments is how many decoded attachments stay in memory. The thinkers of one snapshot read the same few.
const cachedAttachments = 12

// attachments is the folder with the large structures of the notes.
type attachments struct {
	dir string

	mu     sync.Mutex
	opened map[string]*Attachment
}

func newAttachments(dir string) *attachments {
	return &attachments{dir: dir, opened: make(map[string]*Attachment)}
}

func (a *attachments) path(hash string) string {
	return filepath.Join(a.dir, hash+".json.gz")
}

// put stores canonical JSON under its hash. A file that is there already holds the same content.
func (a *attachments) put(hash string, data []byte) error {
	switch _, err := os.Stat(a.path(hash)); {
	case err == nil:
		return nil
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("store attachment: %w", err)
	}
	return atomicfile.WriteTo(a.path(hash), 0o644, func(w io.Writer) error {
		// The default level, not the best one: on the 800 MB of attachments of a Kafka board the best level took 19 s
		// and the default 7 s, for files 5 % larger.
		zipped := gzip.NewWriter(w)
		_, err := zipped.Write(data)
		return errors.Join(err, zipped.Close())
	})
}

func (a *attachments) putAll(files map[string][]byte) error {
	for hash, data := range files {
		if err := a.put(hash, data); err != nil {
			return err
		}
	}
	return nil
}

func (a *attachments) open(hash string) *Attachment {
	a.mu.Lock()
	defer a.mu.Unlock()
	if known, found := a.opened[hash]; found {
		return known
	}
	if len(a.opened) >= cachedAttachments {
		clear(a.opened)
	}
	opened := &Attachment{path: a.path(hash), decoded: make(map[reflect.Type]any)}
	a.opened[hash] = opened
	return opened
}

// Attachment is the large structure of a note. The file is read when its content is first asked for.
type Attachment struct {
	path string

	mu      sync.Mutex
	decoded map[reflect.Type]any
}

// Attachment returns the attachment of a note, or nil when it has none.
func (r *Reader) Attachment(n *note.Note) *Attachment {
	if n.Attachment == "" {
		return nil
	}
	return r.files.open(n.Attachment)
}

// JSON returns the stored text, which is canonical JSON.
func (a *Attachment) JSON() (_ jsontext.Value, err error) {
	file, err := os.Open(a.path)
	if err != nil {
		return nil, fmt.Errorf("read attachment: %w", err)
	}
	defer func() { _ = file.Close() }() // only read
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return nil, fmt.Errorf("read attachment %s: %w", a.path, err)
	}
	data, err := io.ReadAll(unzipped)
	if err != nil {
		return nil, fmt.Errorf("read attachment %s: %w", a.path, err)
	}
	return data, nil
}

// DecodeAttachment reads an attachment into a T, one of the attachment types of package kind. The attachment nil, of
// a note without one, gives the zero T. The value is decoded once and shared by all callers: do not change it.
func DecodeAttachment[T any](a *Attachment) (T, error) {
	var value T
	if a == nil {
		return value, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if known, found := a.decoded[reflect.TypeFor[T]()].(T); found {
		return known, nil
	}
	data, err := a.JSON()
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return value, fmt.Errorf("read attachment %s: %w", a.path, err)
	}
	a.decoded[reflect.TypeFor[T]()] = value
	return value, nil
}
